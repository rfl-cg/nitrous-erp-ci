package financeiro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// Boleto com Pix emitido pela API do banco (F-20). Reaproveita a tabela, a numeração, as regras de emissão e a baixa do boleto CNAB:
// só muda quem registra o título (a API, na hora, em vez do arquivo de remessa) e quem avisa o pagamento (o webhook e a consulta,
// em vez do arquivo de retorno). O pagamento entra como um «retorno» (formato api), então a conferência é a mesma tela do CNAB.

const formatoAPI = "api"

// boletoAPI é o que a emissão e a consulta precisam de um boleto do canal API.
type boletoAPI struct {
	ID, LancID, LojaID, ContaID, FormaID uuid.UUID
	Situacao, Codigo, Impresso, NumDoc   string
	SeuNumero                            string
	Criado                               time.Time
	Valor                                decimal.Decimal
	Vencimento                           time.Time
	PessoaID                             *uuid.UUID
}

func carregarBoletoAPI(ctx context.Context, tx pgx.Tx, where string, arg any, travar bool) (*boletoAPI, error) {
	q := `SELECT b.id, b.lancamento_id, b.loja_id, b.conta_bancaria_id, b.forma_pagamento_id, b.situacao, coalesce(b.api_codigo,''), b.nosso_impresso, b.numero_documento,
			coalesce(b.api_seu_numero,''), b.created_at, b.valor, b.vencimento, l.pessoa_id
		FROM boletos b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.canal = 'api' AND ` + where
	if travar {
		q += ` FOR UPDATE OF b`
	}
	var b boletoAPI
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg; q usa where fixo («b.id = $1»)
	err := tx.QueryRow(ctx, q, arg).Scan(&b.ID, &b.LancID, &b.LojaID, &b.ContaID, &b.FormaID, &b.Situacao, &b.Codigo, &b.Impresso, &b.NumDoc, &b.SeuNumero, &b.Criado, &b.Valor, &b.Vencimento, &b.PessoaID)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &b, err
}

// reservarBoletoAPI cria a linha do boleto (ainda sem nosso número) na mesma transação das validações de gerarBoleto.
// A chamada ao banco acontece depois, fora da transação (emitirBoletoAPI).
func reservarBoletoAPI(ctx context.Context, tx pgx.Tx, x linha, cfg *configBoleto) (uuid.UUID, error) {
	var c *conexaoRow
	c, err := conexaoDaConta(ctx, tx, cfg.ContaID, false)
	if err != nil {
		return uuid.Nil, err
	}
	switch {
	case c == nil || !c.Ativo || !c.UsaCobranca:
		return uuid.Nil, apperr.Conflict("A conta do boleto não tem a integração por API ativa com a cobrança ativada (Contas bancárias › Conectar pela API).")
	case c.certVencido():
		return uuid.Nil, errCertVencido()
	}
	pag, err := carregarPagador(ctx, tx, *x.PessoaID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := conferirPagador(pag); err != nil {
		return uuid.Nil, err
	}
	if x.Vencimento.Before(br.HojeData()) {
		return uuid.Nil, apperr.Conflict("O vencimento já passou: o banco só registra boleto com vencimento de hoje em diante. Ajuste o vencimento do lançamento.")
	}
	var aberto bool // um título sem confirmação do banco pode existir lá: não reserva outro antes de conferir
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boletos WHERE lancamento_id = $1 AND canal = 'api' AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao'))`, x.ID).Scan(&aberto); err != nil {
		return uuid.Nil, err
	}
	if aberto {
		return uuid.Nil, apperr.Conflict(msgBoletoPendente)
	}
	escopo := "api:" + cfg.Banco + ":" + cfg.ContaID.String()
	seq, err := db.NextCodigo(ctx, tx, "boleto:"+escopo)
	if err != nil {
		return uuid.Nil, err
	}
	// seuNumero: a referência que o banco guarda; sequência da empresa (única), com zeros à esquerda (o Inter aceita até 15 caracteres; Itaú e C6, 10: o cliente do banco guarda os últimos, veja bancoapi.SeuNumeroDoBanco)
	seqSeu, err := db.NextCodigo(ctx, tx, "boleto-api-seunumero")
	if err != nil {
		return uuid.Nil, err
	}
	id := uuid.Must(uuid.NewV7())
	numDoc := fmt.Sprint(x.Numero)
	if x.Parcelas > 1 {
		numDoc += "/" + fmt.Sprint(x.Parcela)
	}
	var criador *uuid.UUID
	if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
		criador = &a
	}
	if _, err := tx.Exec(ctx, `INSERT INTO boletos (id, tenant_id, loja_id, lancamento_id, forma_pagamento_id, conta_bancaria_id, banco, formato, carteira, convenio, escopo, sequencial,
			nosso_numero, nosso_impresso, nosso_chave, numero_documento, emissao, vencimento, valor, codigo_barras, linha_digitavel, canal, created_by, api_seu_numero)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, 'api', '', '', $7, $8, '', '', $9, $10, $11, $12, $13, '', '', 'api', $14, $15)`,
		id, x.LojaID, x.ID, x.FormaID, cfg.ContaID, cfg.Banco, escopo, seq, fmt.Sprintf("pendente-%d", seq), numDoc, br.HojeData(), x.Vencimento, x.saldo(), criador, fmt.Sprintf("%015d", seqSeu)); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Log(ctx, tx, "lancamento", x.ID, "boleto_gerado", map[string]any{"boleto_id": id, "valor": num.S2(x.saldo()), "banco": cfg.Banco, "canal": "api"})
}

// msgBoletoPendente: o banco pode ter registrado o título sem o Nitrous saber; não se emite outro até conferir.
const msgBoletoPendente = "O banco ainda não confirmou o boleto anterior deste lançamento (a emissão ficou sem resposta). O Nitrous verifica automaticamente em alguns minutos; aguarde antes de gerar outro."

// janelaConfirmacaoBoleto: depois desse tempo sem o banco conhecer o seuNumero, a emissão sem resposta é dada como não registrada.
const janelaConfirmacaoBoleto = 15 * time.Minute

// emissaoIndefinida diz se não dá para saber se o banco registrou o título: tempo esgotado, rede, erro 5xx, 408 ou resposta ilegível.
// Só uma recusa clara (4xx) garante que nada foi criado.
func emissaoIndefinida(err error) bool {
	var eb *bancoapi.ErroBanco
	if errors.As(err, &eb) {
		return eb.Status >= 500 || eb.Status == http.StatusRequestTimeout || eb.Status == http.StatusOK
	}
	return true
}

// emitirBoletoAPI registra o boleto reservado no banco. Recusa clara do banco (4xx) deixa o boleto «rejeitado» com o motivo e libera o
// lançamento para uma nova tentativa. Resultado desconhecido (tempo esgotado, queda de rede, 5xx) deixa «pendente_confirmacao»: o título
// pode existir no banco, então nada é emitido de novo até conferir pelo seuNumero (reconciliarBoletosAPI).
func (s *Service) emitirBoletoAPI(ctx context.Context, boletoID uuid.UUID) error {
	var b *boletoAPI
	var c *conexaoRow
	var ped bancoapi.CobrancaPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if b, err = carregarBoletoAPI(ctx, tx, "b.id = $1", boletoID, true); err != nil || b == nil {
			return err
		}
		if c, err = conexaoDaConta(ctx, tx, b.ContaID, false); err != nil {
			return err
		}
		pag, err := carregarPagador(ctx, tx, *b.PessoaID)
		if err != nil {
			return err
		}
		var mora, multa decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT juros_mora_pct, juros_multa_pct FROM formas_pagamento WHERE id = $1`, b.FormaID).Scan(&mora, &multa); err != nil {
			return err
		}
		cfg, err := carregarConfigBoleto(ctx, tx, b.FormaID)
		if err != nil {
			return err
		}
		var msgs []string
		if cfg != nil {
			msgs = naoVazios(cfg.Instrucao1, cfg.Instrucao2)
		}
		var chavePix string
		if err := tx.QueryRow(ctx, `SELECT coalesce(pix_chave, '') FROM contas_bancarias WHERE id = $1`, b.ContaID).Scan(&chavePix); err != nil {
			return err
		}
		seu := b.SeuNumero
		if seu == "" && c.Banco == bancoapi.BancoInter { // boletos antigos do Inter, ainda não enviados, não têm a sequência: deriva do id como antes
			seu = strings.ReplaceAll(b.ID.String(), "-", "")[:15]
		}
		if seu == "" || (c.Banco != bancoapi.BancoInter && !br.SoDigitos(seu)) { // Itaú e C6: referência numérica da empresa; sem ela não se emite
			return apperr.Conflict("O boleto não tem a referência numérica da empresa. Cancele-o e gere outro.")
		}
		ped = bancoapi.CobrancaPedido{SeuNumero: seu, Valor: b.Valor, Vencimento: b.Vencimento, DiasAgenda: 30,
			Pagador:  bancoapi.Pagador{Nome: pag.Nome, Documento: pag.Documento, Endereco: pag.Endereco, Bairro: pag.Bairro, Cidade: pag.Cidade, UF: pag.UF, CEP: pag.CEP},
			MultaPct: multa, MoraMensalPc: mora, Mensagens: msgs, ChavePix: chavePix}
		return nil
	})
	if err != nil || b == nil {
		return err
	}
	rejeitar := func(motivo string) error {
		return s.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE boletos SET situacao = 'rejeitado', motivo = $2, updated_at = now() WHERE id = $1 AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao')`, b.ID, motivo); err != nil {
				return err
			}
			return audit.Log(ctx, tx, "boleto", b.ID, "api_recusado", map[string]any{"motivo": motivo})
		})
	}
	if temLetras(ped.Pagador.Documento) { // o cadastro mudou depois da reserva: os bancos ficariam só com os números
		_ = rejeitar(msgClienteComLetras)
		return apperr.Conflict(msgClienteComLetras)
	}
	_, banco, err := s.clienteDaConexao(c, "cobranca")
	if err != nil {
		_ = rejeitar(mensagemDe(err))
		return err
	}
	cx, cancela := context.WithTimeout(ctx, 45*time.Second)
	defer cancela()
	codigo, errBanco := banco.EmitirCobranca(cx, ped)
	if errBanco != nil {
		e := erroDoBanco(errBanco)
		if emissaoIndefinida(errBanco) {
			_ = s.db.TxRegistrando(ctx, "financeiro.boleto.pendente_confirmacao", func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `UPDATE boletos SET situacao = 'pendente_confirmacao', motivo = $2, updated_at = now() WHERE id = $1 AND api_codigo IS NULL AND situacao = 'nao_enviado'`, b.ID, mensagemDe(e)); err != nil {
					return err
				}
				return audit.Log(ctx, tx, "boleto", b.ID, "api_sem_resposta", map[string]any{"motivo": mensagemDe(e)})
			})
			return apperr.Conflict(msgBoletoPendente)
		}
		_ = rejeitar(mensagemDe(e))
		return e
	}
	// o código fica gravado já: se a consulta abaixo falhar, a rotina de fundo completa os dados do boleto
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE boletos SET api_codigo = $2, updated_at = now() WHERE id = $1`, b.ID, codigo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "boleto", b.ID, "api_emitido", map[string]any{"codigo": codigo})
	}); err != nil {
		return err
	}
	for tentativa := 0; tentativa < 3; tentativa++ {
		cob, err := banco.ConsultarCobranca(cx, codigo)
		if err != nil {
			break
		}
		if cob.Situacao != bancoapi.CobEmitindo && cob.NossoNumero != "" {
			return s.db.Tx(ctx, func(tx pgx.Tx) error { return aplicarCobrancaAoBoleto(ctx, tx, b.ID, cob) })
		}
		if espera.Dormir(cx, 700*time.Millisecond) != nil {
			return nil
		}
	}
	return nil
}

// aplicarCobrancaAoBoleto copia os dados do banco para o boleto (nosso número, linha digitável, Pix) e acompanha a situação
// (cancelado, expirado, protestado). O pagamento não passa aqui: vai por pagamentoBoletoAPI.
func aplicarCobrancaAoBoleto(ctx context.Context, tx pgx.Tx, boletoID uuid.UUID, cob bancoapi.Cobranca) error {
	var sit string
	if err := tx.QueryRow(ctx, `SELECT situacao FROM boletos WHERE id = $1 FOR UPDATE`, boletoID).Scan(&sit); err != nil {
		return err
	}
	if sit == BoletoPago {
		return nil
	}
	if cob.NossoNumero != "" {
		chave := strings.TrimLeft(br.Digits(cob.NossoNumero), "0")
		if chave == "" {
			chave = "api-" + boletoID.String()
		}
		if _, err := tx.Exec(ctx, `UPDATE boletos SET nosso_numero = $2, nosso_impresso = $2, nosso_chave = $3, codigo_barras = $4, linha_digitavel = $5, api_txid = $6, api_pix_copia_cola = $7,
				api_consultado_em = now(), updated_at = now() WHERE id = $1`, boletoID, cob.NossoNumero, chave, cob.CodigoBarras, cob.LinhaDigitavel, cob.TxID, cob.PixCopiaECola); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE boletos SET api_consultado_em = now() WHERE id = $1`, boletoID); err != nil {
		return err
	}
	novo := ""
	switch cob.Situacao {
	case bancoapi.CobAReceber, bancoapi.CobAtrasada:
		if (sit == BoletoNaoEnviado || sit == BoletoPendenteConfirmacao) && cob.NossoNumero != "" {
			novo = BoletoEnviado
		}
	case bancoapi.CobCancelada, bancoapi.CobExpirada:
		if sit != BoletoCancelado && sit != BoletoRejeitado {
			novo = BoletoCancelado
		}
	case bancoapi.CobFalha:
		if sit == BoletoNaoEnviado || sit == BoletoPendenteConfirmacao {
			novo = BoletoRejeitado
		}
	case bancoapi.CobProtesto:
		if sit == BoletoEnviado {
			novo = BoletoProtestado
		}
	}
	if novo == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE boletos SET situacao = $2, instrucao = NULL, enviado_em = CASE WHEN $2 = 'enviado' THEN coalesce(enviado_em, now()) ELSE enviado_em END,
			confirmado_em = CASE WHEN $2 = 'enviado' THEN coalesce(confirmado_em, now()) ELSE confirmado_em END,
			motivo = CASE WHEN $2 = 'rejeitado' THEN 'O banco não conseguiu emitir o boleto.' ELSE motivo END, updated_at = now() WHERE id = $1`, boletoID, novo); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "boleto", boletoID, "api_"+novo, map[string]any{"situacao_banco": cob.SituacaoBanco})
}

// pagamentoBoletoAPI registra o pagamento confirmado pelo banco. Cria um retorno (formato api) com uma linha; se o valor bate com o
// saldo, baixa na hora pelo mesmo código do retorno CNAB; se não bate (valor menor, lançamento já quitado ou mudado), a linha fica
// pendente na tela de retornos para a conferência de sempre. Idempotente: o mesmo pagamento (código e valor) entra uma só vez.
func (s *Service) pagamentoBoletoAPI(ctx context.Context, tx pgx.Tx, boletoID uuid.UUID, cob bancoapi.Cobranca) (resultado, msg string, err error) {
	b, err := carregarBoletoAPI(ctx, tx, "b.id = $1", boletoID, true)
	if err != nil || b == nil {
		return "", "", err
	}
	if b.Situacao == BoletoPago {
		return "ignorado", "O boleto já estava pago.", nil
	}
	var codBanco string
	if err := tx.QueryRow(ctx, `SELECT banco FROM boletos WHERE id = $1`, boletoID).Scan(&codBanco); err != nil {
		return "", "", err
	}
	sha := token.HashHex("banco-api|" + cob.Codigo + "|" + cob.ValorRecebido.StringFixed(2))
	conteudo, _ := json.Marshal(map[string]any{"banco": codBanco, "codigo": cob.Codigo, "nosso_numero": cob.NossoNumero, "situacao": cob.SituacaoBanco,
		"valor_recebido": cob.ValorRecebido.StringFixed(2), "origem": cob.OrigemRecebimento})
	retornoID := uuid.Must(uuid.NewV7())
	nome := "API " + nomeBanco(codBanco) + " · boleto " + b.NumDoc
	var inserido uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO boleto_retornos (id, tenant_id, loja_id, forma_pagamento_id, banco, formato, arquivo_nome, sha256, conteudo, data_arquivo, ator_nome)
		VALUES ($1, app_tenant(), $2, $3, $4, 'api', $5, $6, $7, $8, $9) ON CONFLICT (tenant_id, sha256) DO NOTHING RETURNING id`,
		retornoID, b.LojaID, b.FormaID, codBanco, nome, sha, string(conteudo), br.HojeData(), authctx.Atual(ctx).Nome).Scan(&inserido)
	if err == pgx.ErrNoRows {
		return "ignorado", "Este pagamento já tinha sido registrado.", nil
	}
	if err != nil {
		return "", "", err
	}
	quando := br.HojeData()
	if !cob.RecebidoEm.IsZero() {
		quando = br.DiaCivil(cob.RecebidoEm)
	}
	juros := decimal.Zero
	if cob.ValorRecebido.GreaterThan(b.Valor) {
		juros = cob.ValorRecebido.Sub(b.Valor)
	}
	itemID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO boleto_retorno_itens (id, tenant_id, retorno_id, ordem, linha, nosso_numero, seu_numero, codigo, tipo, descricao, data_ocorrencia, data_credito, vencimento,
			valor_titulo, valor_pago, juros, boleto_id)
		VALUES ($1, app_tenant(), $2, 1, 1, $3, $4, 'RECEBIDO', 'liquidada', $5, $6, $6, $7, $8, $9, $10, $11)`,
		itemID, retornoID, b.Impresso, b.NumDoc, "Pago pelo "+strings.ToLower(origemPT(cob.OrigemRecebimento)), quando, b.Vencimento, b.Valor, cob.ValorRecebido, juros, boletoID); err != nil {
		return "", "", err
	}
	lanc, err := carregar(ctx, tx, Receber, b.LancID, true)
	if err != nil {
		return "", "", err
	}
	exato := lanc.CanceladoEm == nil && lanc.saldo().Equal(b.Valor) && !cob.ValorRecebido.LessThan(b.Valor)
	if !exato {
		if _, err := tx.Exec(ctx, `UPDATE boleto_retorno_itens SET mensagem = 'Pagamento avisado pelo banco: confira o valor antes de baixar.' WHERE id = $1`, itemID); err != nil {
			return "", "", err
		}
		if err := audit.Log(ctx, tx, "boleto", boletoID, "api_pagamento_conferencia", map[string]any{"valor_pago": num.S2(cob.ValorRecebido), "retorno_id": retornoID}); err != nil {
			return "", "", err
		}
		return "conferencia", "O valor pago não confere com o saldo do lançamento. A linha ficou pendente em Financeiro › Boletos › Retornos para a conferência.", nil
	}
	dOc := quando
	item := itemRetornoDB{id: itemID, tipo: "liquidada", resultado: "pendente", codigo: "RECEBIDO", boletoID: &boletoID, dOc: &dOc, dCr: &dOc, vp: cob.ValorRecebido, juros: juros}
	res, m, baixaID, err := baixarPorRetorno(ctx, tx, nome, item, BoletoRetornoAplicarItem{ID: itemID, Baixar: true}, false)
	if err != nil {
		return "", "", err
	}
	if res == "erro" { // ex.: período fechado: fica para a conferência, com o motivo
		if _, err := tx.Exec(ctx, `UPDATE boleto_retorno_itens SET mensagem = $2 WHERE id = $1`, itemID, m); err != nil {
			return "", "", err
		}
		return "conferencia", m, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE boleto_retorno_itens SET resultado = $2, mensagem = $3, baixa_id = $4 WHERE id = $1`, itemID, res, m, baixaID); err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE boleto_retornos SET status = 'processado', processado_em = now() WHERE id = $1`, retornoID); err != nil {
		return "", "", err
	}
	return "baixado", m, nil
}

func origemPT(o string) string {
	if o == "PIX" {
		return "Pix"
	}
	return "boleto"
}

// ConsultarBoletoAPI pergunta ao banco a situação do boleto e atualiza (inclusive o pagamento, se houver). Quem pede precisa poder baixar.
func (s *Service) ConsultarBoletoAPI(ctx context.Context, boletoID uuid.UUID) (BoletoResumo, error) {
	// a consulta pode baixar o recebimento: exige ver o boleto e poder baixar (a rotina de fundo chama sincronizarBoletoAPI direto)
	if err := perms.Require(ctx, "financeiro.boletos.ver"); err != nil {
		return BoletoResumo{}, err
	}
	if err := exigir(ctx, Receber, "baixar"); err != nil {
		return BoletoResumo{}, err
	}
	if _, err := s.sincronizarBoletoAPI(ctx, boletoID, true); err != nil {
		return BoletoResumo{}, err
	}
	var out BoletoResumo
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { out, e = s.obterBoletoResumo(ctx, tx, boletoID); return })
	return out, err
}

// sincronizarBoletoAPI consulta o banco e aplica o que ele diz. Devolve o resultado do pagamento, quando houve.
// O que o banco responde é a única fonte: um aviso (webhook) só indica qual boleto consultar.
func (s *Service) sincronizarBoletoAPI(ctx context.Context, boletoID uuid.UUID, exigirAcesso bool) (string, error) {
	var b *boletoAPI
	var c *conexaoRow
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if b, err = carregarBoletoAPI(ctx, tx, "b.id = $1", boletoID, false); err != nil || b == nil {
			return err
		}
		if exigirAcesso {
			if err := perms.RequireLoja(ctx, tx, b.LojaID); err != nil {
				return err
			}
		}
		c, err = conexaoDaConta(ctx, tx, b.ContaID, false)
		return err
	})
	if err != nil {
		return "", err
	}
	if b == nil {
		return "", apperr.NotFound("Boleto")
	}
	if b.Codigo == "" {
		return "", apperr.Conflict("Este boleto ainda não foi registrado no banco.")
	}
	_, banco, err := s.clienteDaConexao(c, "cobranca")
	if err != nil {
		return "", err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	cob, errBanco := banco.ConsultarCobranca(cx, b.Codigo)
	if errBanco != nil {
		return "", erroDoBanco(errBanco)
	}
	cob.Codigo = b.Codigo
	var resultado string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := aplicarCobrancaAoBoleto(ctx, tx, boletoID, cob); err != nil {
			return err
		}
		if cob.Situacao == bancoapi.CobRecebida {
			var err error
			resultado, _, err = s.pagamentoBoletoAPI(ctx, tx, boletoID, cob)
			return err
		}
		return nil
	})
	return resultado, err
}

// BaixarBoletoPDF é o download pedido por uma pessoa: confere a impressão e busca o PDF no banco.
func (s *Service) BaixarBoletoPDF(ctx context.Context, boletoID uuid.UUID) ([]byte, error) {
	if err := perms.ExigirImpressao(ctx, "financeiro.boletos"); err != nil {
		return nil, err
	}
	return s.BoletoPDFAPI(ctx, boletoID)
}

// BoletoPDFAPI baixa o boleto em PDF direto do banco.
func (s *Service) BoletoPDFAPI(ctx context.Context, boletoID uuid.UUID) ([]byte, error) {
	if err := perms.Require(ctx, "financeiro.boletos.ver"); err != nil {
		return nil, err
	}
	var b *boletoAPI
	var c *conexaoRow
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoBoleto(ctx, tx, boletoID); err != nil {
			return err
		}
		var err error
		if b, err = carregarBoletoAPI(ctx, tx, "b.id = $1", boletoID, false); err != nil || b == nil {
			return err
		}
		c, err = conexaoDaConta(ctx, tx, b.ContaID, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	if b == nil || b.Codigo == "" {
		return nil, apperr.Conflict("Este boleto não foi emitido pela API do banco.")
	}
	_, banco, err := s.clienteDaConexao(c, "cobranca")
	if err != nil {
		return nil, err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	pdf, errBanco := banco.PDFCobranca(cx, b.Codigo)
	return pdf, erroDoBanco(errBanco)
}

// cancelarBoletoAPI cancela no banco antes de marcar o boleto como cancelado aqui; se o banco recusar, nada muda.
// A loja é conferida aqui, antes de qualquer chamada: o que o banco faz não volta com a transação (vale para todo boleto).
func (s *Service) cancelarBoletoAPI(ctx context.Context, id uuid.UUID) error {
	var b *boletoAPI
	var c *conexaoRow
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoBoleto(ctx, tx, id); err != nil {
			return err
		}
		var err error
		if b, err = carregarBoletoAPI(ctx, tx, "b.id = $1", id, false); err != nil || b == nil {
			return err
		}
		c, err = conexaoDaConta(ctx, tx, b.ContaID, false)
		return err
	})
	if err != nil || b == nil {
		return err
	}
	if b.Codigo == "" {
		switch b.Situacao {
		case BoletoPago, BoletoCancelado, BoletoRejeitado:
			return nil
		}
		// sem código: o banco pode ter registrado o título (emissão sem resposta ou queda no meio). Confere antes de cancelar só aqui.
		if err := s.reconciliarBoletosAPI(ctx, b.ContaID, b.ID); err != nil {
			return apperr.Conflict(msgBoletoPendente)
		}
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			var e error
			b, e = carregarBoletoAPI(ctx, tx, "b.id = $1", id, false)
			return e
		})
		if err != nil || b == nil {
			return err
		}
		if b.Codigo == "" {
			if b.Situacao == BoletoRejeitado {
				return nil
			}
			return apperr.Conflict(msgBoletoPendente)
		}
	}
	switch b.Situacao {
	case BoletoPago, BoletoCancelado, BoletoRejeitado:
		return nil // CancelarBoleto devolve a mensagem certa
	}
	_, banco, err := s.clienteDaConexao(c, "cobranca")
	if err != nil {
		return err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	if errBanco := banco.CancelarCobranca(cx, b.Codigo, "Cancelado no Nitrous ERP"); errBanco != nil {
		// um boleto que o banco já cancelou ou não conhece não impede o cancelamento aqui
		if bancoapi.ErroEhNaoEncontrado(errBanco) {
			return nil
		}
		return erroDoBanco(errBanco)
	}
	return nil
}

// reconciliarBoletosAPI confere no banco os boletos da conta que ficaram sem código (emissão sem resposta ou queda entre a reserva e a
// chamada ao banco). Procura pelo seuNumero: achou, adota o código e segue a vida normal do boleto; não achou e passou a janela de
// confirmação, marca «rejeitado» e libera o lançamento. boletoID zerado = todos da conta.
func (s *Service) reconciliarBoletosAPI(ctx context.Context, contaID, boletoID uuid.UUID) error {
	type pendente struct {
		ID           uuid.UUID
		Seu, Sit     string
		Criado       time.Time
		LancamentoID uuid.UUID
	}
	var c *conexaoRow
	var lista []pendente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if c, err = conexaoDaConta(ctx, tx, contaID, false); err != nil || c == nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, coalesce(api_seu_numero,''), situacao, created_at, lancamento_id FROM boletos
			WHERE canal = 'api' AND conta_bancaria_id = $1 AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao') AND ($2 = '00000000-0000-0000-0000-000000000000'::uuid OR id = $2)
			ORDER BY created_at LIMIT 50`, contaID, boletoID)
		if err != nil {
			return err
		}
		lista, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (pendente, error) {
			var p pendente
			return p, r.Scan(&p.ID, &p.Seu, &p.Sit, &p.Criado, &p.LancamentoID)
		})
		return err
	})
	if err != nil || c == nil || len(lista) == 0 || !c.Ativo || !c.UsaCobranca {
		return err
	}
	_, banco, err := s.clienteDaConexao(c, "cobranca")
	if err != nil {
		return err
	}
	var primeiro error
	for _, p := range lista {
		if p.Seu == "" || (p.Sit == BoletoNaoEnviado && time.Since(p.Criado) < 20*time.Second) { // «nao_enviado» recente ainda pode estar na chamada de emissão
			continue
		}
		cx, cancela := context.WithTimeout(ctx, 30*time.Second)
		codigo, errBanco := banco.BuscarCobranca(cx, p.Seu, p.Criado.AddDate(0, 0, -1), br.HojeData().AddDate(0, 0, 1))
		cancela()
		if errBanco != nil {
			if primeiro == nil {
				primeiro = erroDoBanco(errBanco)
			}
			continue
		}
		if codigo != "" {
			adotado := false
			if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
				tag, e := tx.Exec(ctx, `UPDATE boletos SET api_codigo = $2, situacao = 'nao_enviado', motivo = '', updated_at = now() WHERE id = $1 AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao')`, p.ID, codigo)
				if e != nil {
					return e
				}
				if adotado = tag.RowsAffected() == 1; !adotado {
					return nil
				}
				return audit.Log(ctx, tx, "boleto", p.ID, "api_adotado", map[string]any{"codigo": codigo})
			}); err != nil {
				return err
			}
			if adotado { // completa os dados do boleto (e o pagamento, se já houve) com o que o banco diz
				if _, err := s.sincronizarBoletoAPI(ctx, p.ID, false); err != nil && primeiro == nil {
					primeiro = err
				}
			}
			continue
		}
		if time.Since(p.Criado) < janelaConfirmacaoBoleto {
			continue
		}
		if i, ok := bancoapi.InfoDe(c.Banco); ok && i.SemBusca {
			continue // sem busca no banco, só uma pessoa confere (ConferirEmissaoBoletoAPI): liberar por tempo poderia duplicar o título
		}
		motivo := "O banco não registrou o boleto: a emissão ficou sem resposta e o banco não o localizou. Gere outro."
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			tag, e := tx.Exec(ctx, `UPDATE boletos SET situacao = 'rejeitado', motivo = $2, updated_at = now() WHERE id = $1 AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao')`, p.ID, motivo)
			if e != nil || tag.RowsAffected() == 0 {
				return e
			}
			return audit.Log(ctx, tx, "boleto", p.ID, "api_recusado", map[string]any{"motivo": motivo})
		}); err != nil {
			return err
		}
	}
	return primeiro
}

// conferirBoletosAPIDoLancamento confere no banco um boleto sem código do lançamento antes de uma nova emissão: se o banco o registrou,
// ele é adotado (e a nova emissão é recusada como duplicada); se passou a janela e o banco não o conhece, o lançamento é liberado.
func (s *Service) conferirBoletosAPIDoLancamento(ctx context.Context, lancID uuid.UUID) {
	var id, conta uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, conta_bancaria_id FROM boletos WHERE lancamento_id = $1 AND canal = 'api' AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao') LIMIT 1`, lancID).Scan(&id, &conta)
		if err == pgx.ErrNoRows {
			id = uuid.Nil
			return nil
		}
		return err
	})
	if err != nil || id == uuid.Nil {
		return
	}
	if err := s.reconciliarBoletosAPI(ctx, conta, id); err != nil {
		slog.WarnContext(ctx, "banco api: conferir boleto sem código", "boleto", id, "err", err)
	}
}

type BancoAPIConferirInput struct {
	Registrado bool   `json:"registrado" doc:"true = o boleto existe no banco (informe o código); false = o banco não o registrou (libera o lançamento para gerar outro)"`
	Codigo     string `json:"codigo,omitempty" required:"false" maxLength:"100" doc:"Código do boleto no banco (no C6, o id do boleto no portal); o Nitrous o consulta no banco antes de vincular"`
}

// ConferirEmissaoBoletoAPI resolve uma emissão sem resposta nos bancos que não permitem procurar o título pela referência (C6). Não há
// liberação por tempo: «não foi registrado» libera o lançamento; «foi registrado» vincula o código informado depois de consultá-lo no banco.
func (s *Service) ConferirEmissaoBoletoAPI(ctx context.Context, boletoID uuid.UUID, in BancoAPIConferirInput) (BoletoResumo, error) {
	if err := perms.Require(ctx, "financeiro.boletos.editar"); err != nil {
		return BoletoResumo{}, err
	}
	in.Codigo = strings.TrimSpace(in.Codigo)
	if in.Registrado && in.Codigo == "" {
		return BoletoResumo{}, apperr.Invalid(map[string]string{"codigo": "Informe o código do boleto no banco."})
	}
	var b *boletoAPI
	var c *conexaoRow
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if b, err = carregarBoletoAPI(ctx, tx, "b.id = $1", boletoID, false); err != nil || b == nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, b.LojaID); err != nil {
			return err
		}
		c, err = conexaoDaConta(ctx, tx, b.ContaID, false)
		return err
	})
	if err != nil {
		return BoletoResumo{}, err
	}
	if b == nil {
		return BoletoResumo{}, apperr.NotFound("Boleto")
	}
	if i, ok := bancoapi.InfoDe(conexaoBanco(c)); !ok || !i.SemBusca || b.Codigo != "" || b.Situacao != BoletoPendenteConfirmacao || time.Since(b.Criado) < janelaConfirmacaoBoleto {
		return BoletoResumo{}, apperr.Conflict("Este boleto não está aguardando conferência.")
	}
	if in.Registrado {
		_, banco, err := s.clienteDaConexao(c, "cobranca")
		if err != nil {
			return BoletoResumo{}, err
		}
		cx, cancela := context.WithTimeout(ctx, 30*time.Second)
		defer cancela()
		cob, errBanco := banco.ConsultarCobranca(cx, in.Codigo)
		if errBanco != nil {
			if bancoapi.ErroEhNaoEncontrado(errBanco) {
				return BoletoResumo{}, apperr.Invalid(map[string]string{"codigo": "O banco não reconhece esse código."})
			}
			return BoletoResumo{}, erroDoBanco(errBanco)
		}
		if cob.SeuNumero != "" {
			if !strings.HasSuffix(b.SeuNumero, cob.SeuNumero) {
				return BoletoResumo{}, apperr.Invalid(map[string]string{"codigo": "Esse código é de outro boleto (a referência não confere)."})
			}
		} else if !cob.ValorNominal.Equal(b.Valor) || !cob.Vencimento.Equal(b.Vencimento) { // sem referência na resposta: valor e vencimento têm de bater
			return BoletoResumo{}, apperr.Invalid(map[string]string{"codigo": "O banco não informou a referência desse boleto e o valor ou o vencimento não conferem: confira o código."})
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var tag pgconn.CommandTag
		var e error
		if in.Registrado {
			tag, e = tx.Exec(ctx, `UPDATE boletos SET api_codigo = $2, situacao = 'nao_enviado', motivo = '', updated_at = now() WHERE id = $1 AND api_codigo IS NULL AND situacao = 'pendente_confirmacao'`, b.ID, in.Codigo)
		} else {
			tag, e = tx.Exec(ctx, `UPDATE boletos SET situacao = 'rejeitado', motivo = 'Conferido por um usuário: o banco não registrou o boleto.', updated_at = now() WHERE id = $1 AND api_codigo IS NULL AND situacao = 'pendente_confirmacao'`, b.ID)
		}
		if e != nil {
			return db.UnicaEmConflito(e, "Esse código já está vinculado a outro boleto.", "boletos_api_codigo_uq")
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict("Este boleto não está aguardando conferência.")
		}
		return audit.Log(ctx, tx, "boleto", b.ID, "api_conferido", map[string]any{"registrado": in.Registrado, "codigo": in.Codigo})
	})
	if err != nil {
		return BoletoResumo{}, err
	}
	if in.Registrado {
		if _, err := s.sincronizarBoletoAPI(ctx, b.ID, false); err != nil {
			slog.WarnContext(ctx, "banco api: sincronizar depois de conferir", "boleto", b.ID, "err", err)
		}
	}
	var out BoletoResumo
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) { out, e = s.obterBoletoResumo(ctx, tx, b.ID); return })
	return out, err
}

func conexaoBanco(c *conexaoRow) string {
	if c == nil {
		return ""
	}
	return c.Banco
}
