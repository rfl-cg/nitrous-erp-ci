package vendas

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// GER-01 («quem liberou»): a trilha do gerente que autorizou desconto, regra do vendedor ou alçada no pedido.
// Um só caminho: o código é conferido em autorizacaoGerente (que sabe qual gerente acertou); quem consome a liberação
// (conferirDesconto, ConferirRegrasVendedor, abaixo do custo) chama registrarLiberacao; gravar/gerar venda chamam
// gravarLiberacoes UMA vez, na transação do pedido. A alçada de venda (ALC-02) entra com uma chamada a RegistrarLiberacao.
// A linha é imutável e só vale para liberações novas: pedido já gravado não ganha linha (regra 11).

// Regras que uma liberação pode destravar (CHECK de pedido_liberacoes.regra).
const (
	LibDesconto      = "desconto"
	LibPrecoTravado  = "preco_travado"
	LibParcelas      = "parcelas"
	LibPedidoMinimo  = "pedido_minimo"
	LibForma         = "forma"
	LibTabela        = "tabela"
	LibAbaixoCusto   = "abaixo_custo"
	LibAlcada        = "alcada"
	LibLimiteCredito = "limite_credito"
	LibLimite        = "limite" // PERM-09: limite de valor da pessoa (a referência lista as chaves liberadas)
)

// liberacoesPendentes junta o que o código de gerente liberou até o pedido ser gravado: uma entrada por regra, com as
// referências (valores liberados) sem repetir, na ordem em que apareceram.
type liberacoesPendentes struct {
	mu     sync.Mutex
	regras []string
	refs   map[string][]string
}

// registrarLiberacao anota que a regra foi liberada pelo código de gerente conferido, com valores de referência curtos e
// estáveis (nunca a frase de erro). Sem código válido, não anota. Repetir a mesma regra e referência não duplica.
func registrarLiberacao(ctx context.Context, regra string, refs ...string) {
	v, ok := ctx.Value(chaveGerente{}).(codigoConferido)
	if !ok || !v.ok || v.lib == nil {
		return
	}
	v.lib.mu.Lock()
	defer v.lib.mu.Unlock()
	if v.lib.refs == nil {
		v.lib.refs = map[string][]string{}
	}
	if _, existe := v.lib.refs[regra]; !existe {
		v.lib.regras = append(v.lib.regras, regra)
		v.lib.refs[regra] = nil
	}
	for _, r := range refs {
		if r != "" && !slices.Contains(v.lib.refs[regra], r) {
			v.lib.refs[regra] = append(v.lib.refs[regra], r)
		}
	}
}

// refLiberacao junta as referências de uma regra: as 3 primeiras e «e mais N».
func refLiberacao(refs []string) string {
	if len(refs) <= 3 {
		return strings.Join(refs, ", ")
	}
	return fmt.Sprintf("%s e mais %d", strings.Join(refs[:3], ", "), len(refs)-3)
}

// gravarLiberacoes grava (e esvazia) o que foi anotado, na transação do pedido: uma linha por regra. Sem anotação, nada.
func gravarLiberacoes(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID) error {
	v, ok := ctx.Value(chaveGerente{}).(codigoConferido)
	if !ok || !v.ok || v.lib == nil {
		return nil
	}
	v.lib.mu.Lock()
	regras, refs := v.lib.regras, v.lib.refs
	v.lib.regras, v.lib.refs = nil, nil
	v.lib.mu.Unlock()
	if len(regras) > 0 {
		// Q14: na liberação pela aprovação o solicitante é quem pediu; quem está logado é o próprio gerente, que não é autoaprovação
		ctx := ctx
		if pr := authctx.Atual(ctx); v.pelaAprovacao && pr.Beneficiario != uuid.Nil {
			nome, _, err := db.NomeDe(ctx, tx, "users", pr.Beneficiario)
			if err != nil {
				return err
			}
			pr.Nome = nome
			pr.UserID, pr.Beneficiario = pr.Beneficiario, uuid.Nil
			ctx = authctx.With(ctx, pr)
		}
		// a trilha «quem liberou» é incondicional; só com as aprovações v2 ligadas o registro também recusa (anti-autoaprovação)
		if err := aprovacao.Presencial(ctx, tx, pedidoID, v.funcionario, strings.Join(regras, ", "), aprovacao.Ativa(ctx, aprovacao.Venda)); err != nil {
			return err
		}
	}
	for _, r := range regras {
		if err := RegistrarLiberacao(ctx, tx, pedidoID, r, v.funcionario, refLiberacao(refs[r])); err != nil {
			return err
		}
	}
	return nil
}

// RegistrarLiberacaoSemHistorico grava só a linha da trilha, para quem já tem o próprio evento no histórico (o limite de
// crédito, `limite_liberado`).
func RegistrarLiberacaoSemHistorico(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, regra string, liberadoPor uuid.UUID, valorRef string) error {
	_, err := tx.Exec(ctx, `INSERT INTO pedido_liberacoes (id, pedido_id, regra, liberado_por, valor_ref) VALUES ($1, $2, $3, $4, $5)`,
		uuid.Must(uuid.NewV7()), pedidoID, regra, liberadoPor, valorRef)
	return err
}

// RegistrarLiberacao grava uma linha da trilha e o evento no histórico do pedido. É o ponto único: a aprovação de alçada
// (ALC-02) chama esta função com o aprovador.
func RegistrarLiberacao(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, regra string, liberadoPor uuid.UUID, valorRef string) error {
	var nome string
	if err := tx.QueryRow(ctx, `WITH n AS (
			INSERT INTO pedido_liberacoes (id, pedido_id, regra, liberado_por, valor_ref) VALUES ($1, $2, $3, $4, $5) RETURNING liberado_por
		) SELECT f.nome FROM funcionarios f JOIN n ON n.liberado_por = f.id`,
		uuid.Must(uuid.NewV7()), pedidoID, regra, liberadoPor, valorRef).Scan(&nome); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "pedido", pedidoID, "liberacao_gerente", map[string]string{"regra": regra, "liberado_por": nome, "valor_ref": valorRef})
}

// PedidoLiberacao é uma linha de «quem liberou» do pedido.
type PedidoLiberacao struct {
	Regra       string    `json:"regra" enum:"desconto,preco_travado,parcelas,pedido_minimo,forma,tabela,abaixo_custo,alcada,limite_credito,limite" doc:"O que o gerente liberou"`
	LiberadoPor string    `json:"liberado_por" doc:"Nome do gerente (ou aprovador) que liberou"`
	ValorRef    string    `json:"valor_ref" doc:"O valor liberado, em texto (ex.: «12,00%» de desconto)"`
	CriadaEm    time.Time `json:"criada_em"`
}

func carregarLiberacoes(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID) ([]PedidoLiberacao, error) {
	rows, err := tx.Query(ctx, `SELECT l.regra, f.nome, l.valor_ref, l.criada_em FROM pedido_liberacoes l
		JOIN funcionarios f ON f.id = l.liberado_por WHERE l.pedido_id = $1 ORDER BY l.criada_em, l.id`, pedidoID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[PedidoLiberacao])
	if out == nil {
		out = []PedidoLiberacao{}
	}
	return out, err
}
