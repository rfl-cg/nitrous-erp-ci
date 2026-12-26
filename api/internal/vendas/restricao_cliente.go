package vendas

import (
	"context"
	"errors"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/acesso"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
)

// CAD-04: cliente «bloqueado» não vira venda (o orçamento segue livre) a não ser com o código de gerente, que libera só esta
// venda e deixa quem liberou no histórico do cliente. «Em espera» só avisa: o aviso sai em avisosDoPedido, junto dos demais (OE-05).
// A volta pela data de liberação é feita na leitura (cadastros.LerRestricao); aqui não há job.

// CampoClienteBloqueado é o campo do erro 422 que diz «cliente bloqueado» (a tela o reconhece por ele, não pelo texto).
// O código de gerente errado volta em «codigo_gerente».
const CampoClienteBloqueado = "cliente_bloqueado"

type chaveImportacao struct{}

// ComImportacaoExterna marca o contexto de quem cria a venda DEPOIS de ela já ter acontecido fora (importação de pedido de canal):
// o bloqueio do cliente não vale, porque a venda é fato consumado, e o histórico do cliente registra o evento. Só o importador
// chama; nenhuma rota de API ou MCP o faz.
func ComImportacaoExterna(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveImportacao{}, true)
}

func importacaoExterna(ctx context.Context) bool {
	v, _ := ctx.Value(chaveImportacao{}).(bool)
	return v
}

// clienteMudou diz se a venda é nova (antes nulo) ou trocou de cliente: só então o bloqueio do cliente vale (L1).
func clienteMudou(antes *Pedido, novo *uuid.UUID) bool {
	if antes == nil {
		return true
	}
	if antes.ClienteID == nil || novo == nil {
		return antes.ClienteID != novo
	}
	return *antes.ClienteID != *novo
}

// conferirClienteVenda barra a venda de um cliente bloqueado (`aplica` é falso para orçamento e para edição que não troca o cliente).
// `codigo` é o código de gerente informado (já conferido por autorizacaoGerente antes da transação).
func conferirClienteVenda(ctx context.Context, tx pgx.Tx, loja uuid.UUID, aplica bool, clienteID *uuid.UUID, codigo string) error {
	if !aplica || clienteID == nil {
		return nil
	}
	nome, r, err := cadastros.LerRestricao(ctx, tx, *clienteID, "venda")
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // cliente de outra empresa ou inexistente: quem valida o id é o confere do pedido
	}
	if err != nil || r.Situacao != cadastros.RestricaoBloqueado {
		return err
	}
	if importacaoExterna(ctx) {
		return audit.Log(ctx, tx, "cliente", *clienteID, "venda_importada_cliente_bloqueado", map[string]any{"motivo": r.Motivo, "libera_em": r.LiberaEm})
	}
	lim, err := carregarLimitesDoPedido(ctx, tx, loja)
	if err != nil {
		return err
	}
	if n, ok := lim.Numero("credito.vender_cliente_bloqueado"); ok {
		switch n.Classificar(decimal.NewFromInt(1)) {
		case acesso.FaixaLivre:
			return nil
		case acesso.FaixaNegado:
			return apperr.Conflict("Seu limite não permite vender a cliente bloqueado.")
		}
	}
	if strings.TrimSpace(codigo) == "" {
		return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{CampoClienteBloqueado: r.Aviso(nome) + " Faça apenas o orçamento ou solicite o código de gerente para liberar esta venda."})
	}
	v, _ := ctx.Value(chaveGerente{}).(codigoConferido)
	if !codigoGerenteValido(ctx, codigo) {
		return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": "Código de gerente inválido."})
	}
	return audit.Log(ctx, tx, "cliente", *clienteID, "venda_liberada_gerente", map[string]any{"liberado_por": v.gerente, "motivo": r.Motivo, "libera_em": r.LiberaEm})
}

// recusarCopiaDeBloqueado: copiar uma venda cria outra venda, então o cliente bloqueado também a barra. A cópia não leva código
// de gerente (a rota não tem corpo): a mensagem manda liberar o cliente ou fazer a venda nova com o código.
func recusarCopiaDeBloqueado(ctx context.Context, tx pgx.Tx, clienteID *uuid.UUID) error {
	if clienteID == nil {
		return nil
	}
	nome, r, err := cadastros.LerRestricao(ctx, tx, *clienteID, "venda")
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || r.Situacao != cadastros.RestricaoBloqueado {
		return err
	}
	return apperr.Conflict(r.Aviso(nome) + " Não é possível copiar a venda:  faça um orçamento ou uma venda nova com o código de gerente.")
}

// ConferirCodigoGerente confere o código de gerente fora de transação e devolve o nome do gerente. Serve a quem fora de vendas
// precisa da mesma autorização (CAD-04: tirar o bloqueio de um cliente). Respeita o limite de tentativas e a regra de o gerente
// não se autorizar com o próprio código.
func (s *Service) ConferirCodigoGerente(ctx context.Context, codigo string) (string, error) {
	if strings.TrimSpace(codigo) == "" {
		return "", apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": "Informe o código de gerente."})
	}
	ctx, err := s.autorizacaoGerente(ctx, codigo)
	if err != nil {
		return "", err
	}
	if !codigoGerenteValido(ctx, codigo) {
		return "", apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": "Código de gerente inválido."})
	}
	v, _ := ctx.Value(chaveGerente{}).(codigoConferido)
	return v.gerente, nil
}
