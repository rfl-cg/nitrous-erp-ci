package financeiro

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Boleto bancário: nasce de um lançamento a receber cuja forma de pagamento emite boletos, é impresso pelo Nitrous
// e registrado no banco por arquivo de remessa (CNAB 240 ou 400); o retorno do banco baixa o lançamento.

const (
	BoletoNaoEnviado = "nao_enviado"
	BoletoEnviado    = "enviado"
	BoletoPago       = "pago"
	BoletoCancelado  = "cancelado"
	BoletoProtestado = "protestado"
	BoletoRejeitado  = "rejeitado"
	// BoletoPendenteConfirmacao: emissão pela API sem resposta do banco; o título pode existir lá (F-20).
	BoletoPendenteConfirmacao = "pendente_confirmacao"
)

type BoletoResumo struct {
	ID                uuid.UUID  `json:"id"`
	LancamentoID      uuid.UUID  `json:"lancamento_id"`
	LancamentoNumero  int64      `json:"lancamento_numero" doc:"Código interno do lançamento"`
	Descricao         string     `json:"descricao"`
	Parcela           int        `json:"parcela"`
	Parcelas          int        `json:"parcelas"`
	EntidadeID        *uuid.UUID `json:"entidade_id"`
	EntidadeNome      string     `json:"entidade_nome"`
	EntidadeFantasia  string     `json:"entidade_fantasia"`
	FormaPagamentoID  uuid.UUID  `json:"forma_pagamento_id"`
	FormaNome         string     `json:"forma_nome"`
	ContaBancariaNome string     `json:"conta_bancaria_nome"`
	Banco             string     `json:"banco"`
	BancoNome         string     `json:"banco_nome"`
	Formato           string     `json:"formato" enum:"cnab240,cnab400"`
	NossoNumero       string     `json:"nosso_numero" doc:"Texto conforme impresso no boleto"`
	NumeroDocumento   string     `json:"numero_documento"`
	Emissao           string     `json:"emissao"`
	Vencimento        string     `json:"vencimento"`
	Valor             string     `json:"valor"`
	Situacao          string     `json:"situacao" enum:"nao_enviado,enviado,pago,cancelado,protestado,rejeitado,pendente_confirmacao"`
	Motivo            string     `json:"motivo" doc:"Motivo informado pelo banco (rejeição)"`
	Instrucao         string     `json:"instrucao" enum:"baixa,protesto," doc:"Instrução pendente: será incluída na próxima remessa"`
	EnviadoEm         *time.Time `json:"enviado_em"`
	ConfirmadoEm      *time.Time `json:"confirmado_em" doc:"O banco confirmou o registro"`
	PagoEm            string     `json:"pago_em"`
	ValorPago         string     `json:"valor_pago"`
	PlanoContaCodigo  string     `json:"plano_conta_codigo"`
	PlanoContaNome    string     `json:"plano_conta_nome"`
	CentroCustoNome   string     `json:"centro_custo_nome"`
	Competencia       string     `json:"competencia"`
	DataBaixa         string     `json:"data_baixa" doc:"Compensação: data da baixa do lançamento"`
	LojaNome          string     `json:"loja_nome"`
	NFe               string     `json:"nfe"`
	NFSe              string     `json:"nfse"`
	LinhaDigitavel    string     `json:"linha_digitavel"`
	Canal             string     `json:"canal" enum:"cnab,api" doc:"cnab = arquivo de remessa e retorno; api = emitido e atualizado pela API do banco (boleto com Pix)"`
	PixCopiaECola     string     `json:"pix_copia_e_cola" doc:"Pix copia e cola do boleto com Pix (só no canal api)"`
	AConferir         bool       `json:"a_conferir" doc:"Emissão sem resposta em um banco que não permite consultar o título: é necessário conferir no banco e informar se foi registrado (conferir-emissao)"`
}

type BoletoSituacaoSoma struct {
	Situacao   string `json:"situacao" enum:"nao_enviado,enviado,pago,cancelado,protestado,rejeitado,pendente_confirmacao"`
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
}

type PaginaBoletos struct {
	Items   []BoletoResumo       `json:"items"`
	Total   int                  `json:"total"`
	Page    int                  `json:"page"`
	PerPage int                  `json:"per_page"`
	Soma    string               `json:"soma" doc:"Soma dos valores filtrados"`
	Resumo  []BoletoSituacaoSoma `json:"resumo" doc:"Quantidade e valor por situação, no período e na busca (ignora o filtro de situação)"`
}

type FiltroBoletos struct {
	Q                string `query:"q" doc:"Descrição, cliente, nosso número ou código interno"`
	LojaID           string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	LancamentoID     string `query:"lancamento_id"`
	Numero           int64  `query:"numero" doc:"Código interno do lançamento"`
	NossoNumero      string `query:"nosso_numero" doc:"Nº do boleto (nosso número)"`
	Descricao        string `query:"descricao"`
	PessoaID         string `query:"pessoa_id" doc:"Cliente"`
	PlanoContaID     string `query:"plano_conta_id"`
	CentroCustoID    string `query:"centro_custo_id"`
	FormaPagamentoID string `query:"forma_pagamento_id"`
	ContaBancariaID  string `query:"conta_bancaria_id"`
	Situacao         string `query:"situacao" enum:"nao_enviado,enviado,pago,cancelado,protestado,rejeitado,pendente_confirmacao,pendente_remessa," doc:"pendente_remessa = itens incluídos na remessa: não enviados e instruções pendentes"`
	De               string `query:"de" doc:"Vencimento inicial (AAAA-MM-DD)"`
	Ate              string `query:"ate" doc:"Vencimento final (AAAA-MM-DD)"`
	CompetenciaDe    string `query:"competencia_de"`
	CompetenciaAte   string `query:"competencia_ate"`
	ValorDe          string `query:"valor_de"`
	ValorAte         string `query:"valor_ate"`
	NFe              string `query:"nfe"`
	NFSe             string `query:"nfse"`
	Sort             string `query:"sort" enum:"vencimento,emissao,valor,situacao,nosso_numero,entidade,numero," doc:"Padrão: vencimento"`
	Order            string `query:"order" enum:"asc,desc,"`
	Page             int    `query:"page" default:"1" minimum:"1"`
	PerPage          int    `query:"per_page" minimum:"1" maximum:"500"`
}

const boletoFrom = ` FROM boletos b
	JOIN lancamentos l ON l.id = b.lancamento_id
	JOIN lojas lj ON lj.id = b.loja_id
	JOIN formas_pagamento fp ON fp.id = b.forma_pagamento_id
	JOIN contas_bancarias cb ON cb.id = b.conta_bancaria_id
	JOIN plano_contas pc ON pc.id = l.plano_conta_id
	LEFT JOIN pessoas p ON p.id = l.pessoa_id
	LEFT JOIN centros_custo cc ON cc.id = l.centro_custo_id`

const boletoSelect = `SELECT b.id, b.lancamento_id, l.numero, l.descricao, l.parcela, l.parcelas, l.pessoa_id, coalesce(p.razao_social, p.nome, ''), coalesce(p.nome, ''),
	b.forma_pagamento_id, fp.nome, cb.nome, b.banco, b.formato, b.nosso_impresso, b.numero_documento, b.emissao, b.vencimento, b.valor, b.situacao, b.motivo, coalesce(b.instrucao, ''),
	b.enviado_em, b.confirmado_em, b.pago_em, b.valor_pago, pc.codigo, pc.nome, coalesce(cc.nome, ''), l.competencia, l.data_baixa, lj.nome, coalesce(l.nfe, ''), coalesce(l.nfse, ''),
	b.linha_digitavel, b.canal, b.api_pix_copia_cola,
	(b.canal = 'api' AND b.api_codigo IS NULL AND b.situacao = 'pendente_confirmacao' AND b.created_at < now() - interval '15 minutes')` + boletoFrom

func nomeBanco(codigo string) string {
	for _, b := range cnab.Catalogo() {
		if b.Codigo == codigo {
			return b.Nome
		}
	}
	if i, ok := bancoapi.InfoDe(codigo); ok { // banco só com API (Inter, C6)
		return i.Nome
	}
	return codigo
}

func lerBoleto(r pgx.CollectableRow) (BoletoResumo, error) {
	var b BoletoResumo
	var emissao, venc, comp time.Time
	var pagoEm, dataBaixa *time.Time
	var valor decimal.Decimal
	var valorPago *decimal.Decimal
	err := r.Scan(&b.ID, &b.LancamentoID, &b.LancamentoNumero, &b.Descricao, &b.Parcela, &b.Parcelas, &b.EntidadeID, &b.EntidadeNome, &b.EntidadeFantasia,
		&b.FormaPagamentoID, &b.FormaNome, &b.ContaBancariaNome, &b.Banco, &b.Formato, &b.NossoNumero, &b.NumeroDocumento, &emissao, &venc, &valor, &b.Situacao, &b.Motivo, &b.Instrucao,
		&b.EnviadoEm, &b.ConfirmadoEm, &pagoEm, &valorPago, &b.PlanoContaCodigo, &b.PlanoContaNome, &b.CentroCustoNome, &comp, &dataBaixa, &b.LojaNome, &b.NFe, &b.NFSe, &b.LinhaDigitavel, &b.Canal, &b.PixCopiaECola, &b.AConferir)
	if i, ok := bancoapi.InfoDe(b.Banco); !ok || !i.SemBusca {
		b.AConferir = false // nos demais bancos o Nitrous confere sozinho pelo seuNumero
	}
	b.BancoNome = nomeBanco(b.Banco)
	b.Emissao, b.Vencimento, b.Competencia = emissao.Format("2006-01-02"), venc.Format("2006-01-02"), comp.Format("2006-01-02")
	b.Valor, b.PagoEm, b.DataBaixa = num.S2(valor), num.DStr(pagoEm), num.DStr(dataBaixa)
	if valorPago != nil {
		b.ValorPago = num.S2(*valorPago)
	}
	return b, err
}

var ordenacoesBoleto = map[string]string{
	"vencimento": "b.vencimento", "emissao": "b.emissao", "valor": "b.valor", "situacao": "b.situacao", "nosso_numero": "b.nosso_chave",
	"entidade": "lower(coalesce(p.razao_social, p.nome, ''))", "numero": "l.numero",
}

// condicoesBoleto monta o WHERE da lista; semSituacao deixa de fora o filtro de situação (cartões de resumo).
// lojasDoFiltro resolve o `loja_id` das listas que aceitam "todas" numa transação curta (vazio = só a loja ativa;
// filtrar=false só quando "todas" e o usuário não tem restrição).
func (s *Service) lojasDoFiltro(ctx context.Context, lojaID string) (lojas []uuid.UUID, filtrar bool, err error) {
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		lojas, filtrar, e = perms.FiltroLojas(ctx, tx, lojaID)
		return
	})
	return
}

func condicoesBoleto(fl FiltroBoletos, f apperr.Fields, semSituacao bool, lojas []uuid.UUID, filtrar bool) ([]string, []any) {
	c := db.NovasCondicoes("true")
	if filtrar {
		c.Add("b.loja_id = ANY(?)", lojas)
	}
	maps.Copy(f, c.AddIDs(db.ColID{Col: "b.lancamento_id", ID: fl.LancamentoID}, db.ColID{Col: "l.pessoa_id", ID: fl.PessoaID},
		db.ColID{Col: "b.forma_pagamento_id", ID: fl.FormaPagamentoID}, db.ColID{Col: "b.conta_bancaria_id", ID: fl.ContaBancariaID}))
	if id, ok := db.IDFiltro(f, "plano_conta_id", fl.PlanoContaID); ok {
		c.Add("(l.plano_conta_id = ? OR EXISTS (SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id = l.id AND r.plano_conta_id = ?))", id)
	}
	if id, ok := db.IDFiltro(f, "centro_custo_id", fl.CentroCustoID); ok {
		c.Add("(l.centro_custo_id = ? OR EXISTS (SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id = l.id AND r.centro_custo_id = ?))", id)
	}
	if fl.Numero > 0 {
		c.Add("l.numero = ?", fl.Numero)
	}
	if d := br.Digits(fl.NossoNumero); c.Digitado(fl.NossoNumero, d) {
		c.Add("b.nosso_chave LIKE ?", busca.Contem(strings.TrimLeft(d, "0")))
	}
	if t := strings.TrimSpace(fl.Descricao); t != "" {
		c.Add(busca.SemAcento("l.descricao")+" LIKE ?", busca.Contem(busca.Norm(t))) // sem acento nem caixa
	}
	if t := strings.TrimSpace(fl.NFe); t != "" {
		c.Add("l.nfe ILIKE ?", busca.Contem(t))
	}
	if t := strings.TrimSpace(fl.NFSe); t != "" {
		c.Add("l.nfse ILIKE ?", busca.Contem(t))
	}
	if t := strings.TrimSpace(fl.Q); t != "" {
		like := busca.Contem(t)
		nome := busca.Contem(busca.Norm(t)) // descrição e nomes comparam sem acento nem caixa
		cond := "(" + busca.SemAcento("l.descricao") + " LIKE ?2 OR " + busca.SemAcento("coalesce(p.razao_social, p.nome, '')") + " LIKE ?2 OR " + busca.SemAcento("coalesce(p.nome, '')") + " LIKE ?2 OR b.nosso_impresso ILIKE ?1 OR b.numero_documento ILIKE ?1"
		args := []any{like, nome}
		if v, err := strconv.ParseInt(t, 10, 64); err == nil {
			args = append(args, v)
			cond += " OR l.numero = ?3"
		}
		c.AddArgs(cond+")", args...)
	}
	for _, lim := range []struct{ cond, v string }{{"b.vencimento >= ?", fl.De}, {"b.vencimento <= ?", fl.Ate}, {"l.competencia >= ?", fl.CompetenciaDe}, {"l.competencia <= ?", fl.CompetenciaAte}} {
		if d := num.Data(f, "periodo", lim.v, false); d != nil {
			c.Add(lim.cond, *d)
		}
	}
	if fl.ValorDe != "" {
		c.Add("b.valor >= ?", num.Moeda(f, "valor_de", fl.ValorDe))
	}
	if fl.ValorAte != "" {
		c.Add("b.valor <= ?", num.Moeda(f, "valor_ate", fl.ValorAte))
	}
	if !semSituacao {
		switch fl.Situacao {
		case "":
		case "pendente_remessa":
			c.Raw("(b.canal = 'cnab' AND (b.situacao = 'nao_enviado' OR b.instrucao IS NOT NULL))")
		default:
			c.Add("b.situacao = ?", fl.Situacao)
		}
	}
	return c.Onde, c.Args
}

func (s *Service) ListarBoletos(ctx context.Context, fl FiltroBoletos) (PaginaBoletos, error) {
	if err := perms.Require(ctx, "financeiro.boletos.ver"); err != nil {
		return PaginaBoletos{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaBoletos{Items: []BoletoResumo{}, Resumo: []BoletoSituacaoSoma{}, Page: page, PerPage: per, Soma: "0.00"}
	f := apperr.Fields{}
	lojas, filtrar, err := s.lojasDoFiltro(ctx, fl.LojaID)
	if err != nil {
		return out, err
	}
	where, args := condicoesBoleto(fl, f, false, lojas, filtrar)
	whereResumo, argsResumo := condicoesBoleto(fl, f, true, lojas, filtrar)
	if err := f.Err(); err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(b.valor), 0)`+boletoFrom+` WHERE `+strings.Join(where, " AND "), args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		rr, err := tx.Query(ctx, `SELECT b.situacao, count(*), coalesce(sum(b.valor), 0)`+boletoFrom+` WHERE `+strings.Join(whereResumo, " AND ")+` GROUP BY b.situacao ORDER BY b.situacao`, argsResumo...)
		if err != nil {
			return err
		}
		out.Resumo, err = pgx.CollectRows(rr, func(r pgx.CollectableRow) (BoletoSituacaoSoma, error) {
			var x BoletoSituacaoSoma
			var v decimal.Decimal
			err := r.Scan(&x.Situacao, &x.Quantidade, &v)
			x.Valor = num.S2(v)
			return x, err
		})
		if err != nil {
			return err
		}
		ord := ordenacoesBoleto[fl.Sort]
		if ord == "" {
			ord = "b.vencimento"
		}
		dir := db.DirecaoDe(fl.Order)
		limite, argsJ := j.SQLParam(len(args) + 1)
		args = append(args, argsJ...)
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC (ordenacoesBoleto); limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, boletoSelect+` WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY %s %s, l.numero, b.sequencial%s`, ord, dir, limite), args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerBoleto)
		return err
	})
	if out.Items == nil {
		out.Items = []BoletoResumo{}
	}
	return out, err
}

// ---------- Boleto para imprimir ----------
//
// O boleto impresso é documento do cliente, como o DANFE (permissoes-v2.md §13.3): cedente e pagador saem inteiros, sem o moldador de
// campos (PERM-17). Mascarar o CPF ou o endereço do pagador estragaria o documento que ele recebe.

type BoletoCedente struct {
	Nome         string `json:"nome"`
	Documento    string `json:"documento" doc:"CNPJ ou CPF, só dígitos"`
	AgenciaConta string `json:"agencia_conta" doc:"Agência / código do beneficiário, como impresso"`
}

type BoletoPagador struct {
	Nome      string `json:"nome"`
	Documento string `json:"documento" doc:"CPF ou CNPJ, só dígitos"`
	Endereco  string `json:"endereco"`
	Cidade    string `json:"cidade"`
	UF        string `json:"uf"`
	CEP       string `json:"cep"`
}

type BoletoDetalhe struct {
	BoletoResumo
	BancoDV        string        `json:"banco_dv" doc:"Dígito do código do banco (001-9)"`
	CodigoBarras   string        `json:"codigo_barras" doc:"44 dígitos; a web desenha o código ITF"`
	Carteira       string        `json:"carteira"`
	Especie        string        `json:"especie" enum:"DM,DS,NP,RC"`
	Aceite         bool          `json:"aceite"`
	LocalPagamento string        `json:"local_pagamento"`
	Instrucoes     []string      `json:"instrucoes" doc:"Instruções ao caixa: as da configuração, mais juros e multa da forma de pagamento"`
	Cedente        BoletoCedente `json:"cedente"`
	Pagador        BoletoPagador `json:"pagador"`
	Homologado     bool          `json:"homologado" doc:"Falso enquanto o layout do banco não foi conferido com arquivo real: o boleto impresso mostra o aviso"`
}

// ObterBoleto devolve o boleto pronto para imprimir (linha digitável, código de barras): quem tem «.imprimir» negado não o lê,
// como no PDF do banco. A lista e o histórico seguem; o envio por e-mail usa boletoDetalhe.
func (s *Service) ObterBoleto(ctx context.Context, id uuid.UUID) (BoletoDetalhe, error) {
	if err := perms.ExigirImpressao(ctx, "financeiro.boletos"); err != nil {
		return BoletoDetalhe{}, err
	}
	if err := perms.Require(ctx, "financeiro.boletos.ver"); err != nil {
		return BoletoDetalhe{}, err
	}
	return s.boletoDetalhe(ctx, id)
}

// boletoDetalhe lê o boleto sem conferir a permissão de ver: quem chama já conferiu a sua (o envio por e-mail exige
// financeiro.boletos.editar, que não precisa de .ver). A loja do boleto continua conferida.
func (s *Service) boletoDetalhe(ctx context.Context, id uuid.UUID) (BoletoDetalhe, error) {
	var out BoletoDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoBoleto(ctx, tx, id); err != nil {
			return err
		}
		return detalheBoleto(ctx, tx, id, &out)
	})
	return out, err
}

// detalheBoleto monta o boleto para imprimir, sem conferir permissão: quem chama decide quem pode ver (a tela com login
// confere a permissão e a loja; o portal do cliente confere que o boleto é do cliente do link).
func detalheBoleto(ctx context.Context, tx pgx.Tx, id uuid.UUID, out *BoletoDetalhe) error {
	rows, err := tx.Query(ctx, boletoSelect+` WHERE b.id = $1`, id)
	if err != nil {
		return err
	}
	r, err := pgx.CollectExactlyOneRow(rows, lerBoleto)
	if err == pgx.ErrNoRows {
		return apperr.NotFound("Boleto")
	}
	if err != nil {
		return err
	}
	out.BoletoResumo = r
	var contaID uuid.UUID
	var lojaID uuid.UUID
	var pessoaID *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT b.codigo_barras, b.carteira, b.conta_bancaria_id, b.loja_id, l.pessoa_id FROM boletos b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.id = $1`, id).
		Scan(&out.CodigoBarras, &out.Carteira, &contaID, &lojaID, &pessoaID); err != nil {
		return err
	}
	cfg, err := carregarConfigBoleto(ctx, tx, r.FormaPagamentoID)
	if err != nil {
		return err
	}
	var mora, multa decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT juros_mora_pct, juros_multa_pct FROM formas_pagamento WHERE id = $1`, r.FormaPagamentoID).Scan(&mora, &multa); err != nil {
		return err
	}
	out.Especie = "DM"
	out.LocalPagamento = "Pagável em qualquer banco até o vencimento."
	for _, b := range cnab.Catalogo() {
		if b.Codigo == r.Banco {
			out.BancoDV, out.Homologado = b.DV, b.Homologado
		}
	}
	out.Instrucoes = []string{}
	if cfg != nil {
		out.Especie, out.Aceite = cfg.Especie, cfg.Aceite
		for _, t := range []string{cfg.Instrucao1, cfg.Instrucao2} {
			if t != "" {
				out.Instrucoes = append(out.Instrucoes, t)
			}
		}
	}
	if multa.IsPositive() {
		out.Instrucoes = append(out.Instrucoes, "Multa de "+multa.StringFixed(2)+"% após o vencimento.")
	}
	if mora.IsPositive() {
		out.Instrucoes = append(out.Instrucoes, "Juros de mora de "+mora.StringFixed(2)+"% ao mês.")
	}
	conta, err := carregarContaBoleto(ctx, tx, contaID)
	if err != nil {
		return err
	}
	nome, cnpj, err := carregarLojaBoleto(ctx, tx, lojaID)
	if err != nil {
		return err
	}
	ag := conta.Agencia
	if conta.AgenciaDV != "" {
		ag += "-" + conta.AgenciaDV
	}
	out.Cedente = BoletoCedente{Nome: nome, Documento: br.Doc(cnpj), AgenciaConta: ag + " / " + conta.Conta + "-" + conta.DV}
	if pessoaID != nil {
		p, err := carregarPagador(ctx, tx, *pessoaID)
		if err != nil {
			return err
		}
		out.Pagador = BoletoPagador{Nome: p.Nome, Documento: p.Documento, Endereco: strings.TrimSpace(p.Endereco + " " + p.Bairro), Cidade: p.Cidade, UF: p.UF, CEP: p.CEP}
	}
	return nil
}

// carregarPagador lê nome, documento e endereço principal de um cliente.
func carregarPagador(ctx context.Context, tx pgx.Tx, pessoaID uuid.UUID) (cnab.Pagador, error) {
	var p cnab.Pagador
	var doc *string
	if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome, ''), documento FROM pessoas WHERE id = $1`, pessoaID).Scan(&p.Nome, &doc); err != nil {
		return p, err
	}
	p.Documento = br.Doc(num.Str(doc)) // mantém as letras do CNPJ alfanumérico: só com os números ele pode virar o CPF de outra pessoa
	e, _, err := endereco.Principal(ctx, tx, pessoaID)
	if err != nil {
		return p, err
	}
	p.Endereco = strings.TrimSpace(strings.Join(naoVazios(e.Logradouro, e.Numero, e.Complemento), ", "))
	p.Bairro, p.CEP, p.Cidade, p.UF = e.Bairro, br.Digits(e.CEP), e.Cidade, strings.ToUpper(e.UF)
	return p, nil
}

func naoVazios(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, strings.TrimSpace(x))
		}
	}
	return out
}

// ---------- Gerar boletos ----------

type BoletoGerarInput struct {
	LancamentoIDs []uuid.UUID `json:"lancamento_ids" minItems:"1" maxItems:"200" doc:"Contas a receber cuja forma de pagamento emite boletos"`
	// MP-04d: o MCP não preenche; a conta com link ativo fica em Erros com o código
	ConfirmarLinkAtivo bool `json:"confirmar_link_pagamento_ativo,omitempty" required:"false" doc:"Gerar mesmo com link de pagamento ativo para a conta (nada é cancelado). Apenas por uma pessoa, na tela"`
}

type BoletoGerarErro struct {
	LancamentoID uuid.UUID `json:"lancamento_id"`
	Mensagem     string    `json:"mensagem"`
	Codigo       string    `json:"codigo,omitempty" doc:"Código do erro, quando há um; «link-pagamento-ativo» a tela pode confirmar"`
}

type BoletoGerarResultado struct {
	Gerados []BoletoResumo    `json:"gerados"`
	Erros   []BoletoGerarErro `json:"erros" doc:"Lançamentos que não geraram boleto, com o motivo"`
}

func (s *Service) GerarBoletos(ctx context.Context, in BoletoGerarInput) (BoletoGerarResultado, error) {
	if err := perms.Require(ctx, "financeiro.boletos.criar"); err != nil {
		return BoletoGerarResultado{}, err
	}
	out := BoletoGerarResultado{Gerados: []BoletoResumo{}, Erros: []BoletoGerarErro{}}
	vistos := map[uuid.UUID]bool{}
	for _, lid := range in.LancamentoIDs {
		if vistos[lid] {
			continue
		}
		vistos[lid] = true
		s.conferirBoletosAPIDoLancamento(ctx, lid)
		var gerado BoletoResumo
		var novo uuid.UUID
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			id, err := gerarBoleto(ctx, tx, lid, in.ConfirmarLinkAtivo)
			if err != nil {
				return err
			}
			novo = id
			rows, err := tx.Query(ctx, boletoSelect+` WHERE b.id = $1`, id)
			if err != nil {
				return err
			}
			gerado, err = pgx.CollectExactlyOneRow(rows, lerBoleto)
			return err
		})
		if err == nil && gerado.Canal == "api" {
			// o banco registra na hora (fora da transação); recusa vira erro desta linha e o boleto fica «rejeitado»
			if err = s.emitirBoletoAPI(ctx, novo); err == nil {
				err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) { gerado, e = s.obterBoletoResumo(ctx, tx, novo); return })
			}
		}
		if err != nil {
			if e, ok := apperr.As(err); ok && e.Kind != apperr.KindForbidden && e.Kind != apperr.KindUnauthorized {
				msg := e.Msg
				for _, m := range e.Fields {
					msg = m
					break
				}
				out.Erros = append(out.Erros, BoletoGerarErro{LancamentoID: lid, Mensagem: msg, Codigo: e.Code})
				continue
			}
			return out, err
		}
		out.Gerados = append(out.Gerados, gerado)
	}
	return out, nil
}

// primeiroErro devolve a primeira mensagem de uma lista de campos, em ordem estável.
func primeiroErro(m map[string]string) string {
	for _, k := range []string{"loja", "conta_bancaria_id", "convenio", "carteira", "variacao"} {
		if v := m[k]; v != "" {
			return v
		}
	}
	for _, v := range m {
		return v
	}
	return ""
}

func gerarBoleto(ctx context.Context, tx pgx.Tx, lancID uuid.UUID, confirmarLink bool) (uuid.UUID, error) {
	x, err := carregar(ctx, tx, Receber, lancID, true)
	if err != nil {
		return uuid.Nil, err
	}
	switch {
	case x.CanceladoEm != nil:
		return uuid.Nil, apperr.Conflict("Este lançamento está cancelado.")
	case x.saldo().Sign() <= 0:
		return uuid.Nil, apperr.Conflict("Este lançamento já está quitado: não há saldo para o boleto.")
	case x.TransfID != nil:
		return uuid.Nil, apperr.Conflict("Lançamento de transferência não emite boleto.")
	case x.PessoaID == nil:
		return uuid.Nil, apperr.Conflict("Informe o cliente no lançamento: o boleto precisa de pagador.")
	}
	if err := naMaquininhaImpede(ctx, tx, lancID, "gerar o boleto"); err != nil {
		return uuid.Nil, err
	}
	var emite bool
	if err := tx.QueryRow(ctx, `SELECT emite_boleto FROM formas_pagamento WHERE id = $1`, x.FormaID).Scan(&emite); err != nil {
		return uuid.Nil, err
	}
	if !emite {
		return uuid.Nil, apperr.Conflict("A forma de pagamento “" + x.FormaNome + "” não emite boletos (Financeiro › Contas, plano e categorias › Formas de pagamento).")
	}
	cfg, err := carregarConfigBoleto(ctx, tx, x.FormaID)
	if err != nil {
		return uuid.Nil, err
	}
	if cfg == nil {
		return uuid.Nil, apperr.Conflict("A forma de pagamento “" + x.FormaNome + "” ainda não tem a configuração do boleto (banco, carteira e convênio).")
	}
	var ativo bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boletos WHERE lancamento_id = $1 AND situacao NOT IN ('cancelado','rejeitado'))`, lancID).Scan(&ativo); err != nil {
		return uuid.Nil, err
	}
	if ativo {
		var semConfirmar bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boletos WHERE lancamento_id = $1 AND canal = 'api' AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao'))`, lancID).Scan(&semConfirmar); err != nil {
			return uuid.Nil, err
		}
		if semConfirmar {
			return uuid.Nil, apperr.Conflict(msgBoletoPendente)
		}
		return uuid.Nil, apperr.Conflict("Este lançamento já tem um boleto. Cancele-o antes de gerar outro.")
	}
	if err := conferirLinkAtivo(ctx, tx, lancID, confirmarLink, "o boleto"); err != nil {
		return uuid.Nil, err
	}
	if cfg.Formato == formatoAPI {
		return reservarBoletoAPI(ctx, tx, x, cfg)
	}
	lay, err := cnab.Obter(cfg.Banco, cfg.Formato)
	if err != nil {
		return uuid.Nil, apperr.Conflict(err.Error() + ".")
	}
	conta, err := carregarContaBoleto(ctx, tx, cfg.ContaID)
	if err != nil {
		return uuid.Nil, err
	}
	lojaNome, lojaCNPJ, err := carregarLojaBoleto(ctx, tx, x.LojaID)
	if err != nil {
		return uuid.Nil, err
	}
	ced := cedenteBoleto(*cfg, conta, lojaNome, lojaCNPJ)
	if m := lay.ValidarCedente(ced); len(m) > 0 {
		return uuid.Nil, apperr.Conflict(primeiroErro(m))
	}
	pag, err := carregarPagador(ctx, tx, *x.PessoaID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := conferirPagador(pag); err != nil {
		return uuid.Nil, err
	}
	if x.Vencimento.Before(time.Date(2000, 7, 3, 0, 0, 0, 0, time.UTC)) {
		return uuid.Nil, apperr.Conflict("Vencimento anterior a 03/07/2000 não é aceito em boleto.")
	}
	escopo := ced.Escopo(cfg.Banco)
	seq, err := db.NextCodigo(ctx, tx, "boleto:"+escopo)
	if err != nil {
		return uuid.Nil, err
	}
	bol, err := cnab.Emitir(lay, ced, seq, x.Vencimento, x.saldo())
	if err != nil {
		return uuid.Nil, apperr.Conflict(err.Error() + ".")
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
			nosso_numero, nosso_impresso, nosso_chave, numero_documento, emissao, vencimento, valor, codigo_barras, linha_digitavel, created_by)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)`,
		id, x.LojaID, lancID, x.FormaID, cfg.ContaID, cfg.Banco, cfg.Formato, cfg.Carteira, cfg.Convenio, escopo, seq,
		bol.Nosso.Arquivo, bol.Nosso.Impresso, lay.ChaveNosso(bol.Nosso.Arquivo), numDoc, br.HojeData(), x.Vencimento, x.saldo(), bol.CodigoBarras, bol.LinhaDigitavel, criador); err != nil {
		return uuid.Nil, err
	}
	dados := map[string]any{"boleto_id": id, "nosso_numero": bol.Nosso.Impresso, "valor": num.S2(x.saldo()), "banco": cfg.Banco}
	if err := audit.Log(ctx, tx, "lancamento", lancID, "boleto_gerado", dados); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Log(ctx, tx, "boleto", id, "gerado", dados)
}

// msgClienteComLetras: o arquivo CNAB e as APIs de boleto daqui só levam documento numérico (aceitar letras depende
// do leiaute de cada banco).
const msgClienteComLetras = "O CNPJ do cliente tem letras, e o boleto ainda não aceita este formato."

func temLetras(doc string) bool { return strings.ContainsFunc(doc, unicode.IsLetter) }

// conferirPagador diz se o pagador pode ir ao banco: nome e CPF ou CNPJ válido e numérico. Vale para o boleto
// (arquivo e API) e para o devedor do Pix, que é opcional e fica de fora quando há erro.
func conferirPagador(p cnab.Pagador) error {
	switch {
	case strings.TrimSpace(p.Nome) == "" || !br.ValidDoc(p.Documento):
		return apperr.Conflict("O cliente " + p.Nome + " precisa de CPF ou CNPJ válido para receber boleto.")
	case temLetras(p.Documento):
		return apperr.Conflict(msgClienteComLetras)
	}
	return nil
}

// ---------- Cancelar e protestar ----------

// travarBoleto lê o boleto com bloqueio de linha.
func travarBoleto(ctx context.Context, tx pgx.Tx, id uuid.UUID) (situacao string, instrucao *string, err error) {
	err = tx.QueryRow(ctx, `SELECT situacao, instrucao FROM boletos WHERE id = $1 FOR UPDATE`, id).Scan(&situacao, &instrucao)
	if err == pgx.ErrNoRows {
		return "", nil, apperr.NotFound("Boleto")
	}
	return
}

// exigirLojaDoBoleto recusa o boleto de uma loja a que o usuário não tem acesso (boleto que não existe passa: quem chama dá o 404).
func exigirLojaDoBoleto(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM boletos WHERE id = $1`, id).Scan(&loja); err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return perms.RequireLoja(ctx, tx, loja)
}

func (s *Service) obterBoletoResumo(ctx context.Context, tx pgx.Tx, id uuid.UUID) (BoletoResumo, error) {
	if err := exigirLojaDoBoleto(ctx, tx, id); err != nil {
		return BoletoResumo{}, err
	}
	rows, err := tx.Query(ctx, boletoSelect+` WHERE b.id = $1`, id)
	if err != nil {
		return BoletoResumo{}, err
	}
	return pgx.CollectExactlyOneRow(rows, lerBoleto)
}

// CancelarBoleto: o boleto que ainda não foi ao banco é cancelado na hora; o que já foi enviado fica cancelado
// aqui e leva um pedido de baixa na próxima remessa.
func (s *Service) CancelarBoleto(ctx context.Context, id uuid.UUID) (BoletoResumo, error) {
	if err := perms.Require(ctx, "financeiro.boletos.editar"); err != nil {
		return BoletoResumo{}, err
	}
	var out BoletoResumo
	if err := s.cancelarBoletoAPI(ctx, id); err != nil { // boleto do canal API: o banco cancela primeiro
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		sit, _, err := travarBoleto(ctx, tx, id)
		if err != nil {
			return err
		}
		var canal string
		if err := tx.QueryRow(ctx, `SELECT canal FROM boletos WHERE id = $1`, id).Scan(&canal); err != nil {
			return err
		}
		var instr *string
		if canal == "api" && (sit == BoletoEnviado || sit == BoletoProtestado) {
			sit = BoletoNaoEnviado // o banco já cancelou: não há pedido de baixa na remessa
		}
		switch sit {
		case BoletoNaoEnviado:
		case BoletoEnviado, BoletoProtestado:
			v := "baixa"
			instr = &v
		case BoletoPago:
			return apperr.Conflict("Este boleto já foi pago.")
		case BoletoCancelado:
			return apperr.Conflict("Este boleto já está cancelado.")
		case BoletoPendenteConfirmacao:
			return apperr.Conflict(msgBoletoPendente)
		default:
			return apperr.Conflict("Este boleto foi rejeitado pelo banco: gere outro.")
		}
		if _, err := tx.Exec(ctx, `UPDATE boletos SET situacao = 'cancelado', instrucao = $2, updated_at = now() WHERE id = $1`, id, instr); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "boleto", id, "cancelado", map[string]any{"situacao_anterior": sit, "pedido_de_baixa": instr != nil}); err != nil {
			return err
		}
		out, err = s.obterBoletoResumo(ctx, tx, id)
		return err
	})
	return out, err
}

// ProtestarBoleto pede o protesto na próxima remessa. Só boleto enviado e vencido.
func (s *Service) ProtestarBoleto(ctx context.Context, id uuid.UUID) (BoletoResumo, error) {
	if err := perms.Require(ctx, "financeiro.boletos.editar"); err != nil {
		return BoletoResumo{}, err
	}
	var out BoletoResumo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// antes de tudo: as recusas abaixo contam a situação do boleto e do cliente
		if err := exigirLojaDoBoleto(ctx, tx, id); err != nil {
			return err
		}
		sit, instr, err := travarBoleto(ctx, tx, id)
		if err != nil {
			return err
		}
		var venc time.Time
		if err := tx.QueryRow(ctx, `SELECT vencimento FROM boletos WHERE id = $1`, id).Scan(&venc); err != nil {
			return err
		}
		var canal string
		if err := tx.QueryRow(ctx, `SELECT canal FROM boletos WHERE id = $1`, id).Scan(&canal); err != nil {
			return err
		}
		switch {
		case canal == "api":
			return apperr.Conflict("O protesto dos boletos emitidos pela API é pedido no internet banking do banco.")
		case sit != BoletoEnviado:
			return apperr.Conflict("Só boleto enviado ao banco pode ser protestado.")
		case !venc.Before(br.HojeData()):
			return apperr.Conflict("O boleto ainda não venceu.")
		case instr != nil:
			return apperr.Conflict("Já existe uma instrução pendente para este boleto.")
		}
		// a remessa recusa o protesto de pagador com CNPJ de letras: se o pedido ficasse gravado, o arquivo inteiro não sairia
		var pessoaID *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT l.pessoa_id FROM boletos b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.id = $1`, id).Scan(&pessoaID); err != nil {
			return err
		}
		if pessoaID != nil {
			pag, err := carregarPagador(ctx, tx, *pessoaID)
			if err != nil {
				return err
			}
			if temLetras(pag.Documento) {
				return apperr.Conflict(msgClienteComLetras)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE boletos SET instrucao = 'protesto', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "boleto", id, "protesto_solicitado", nil); err != nil {
			return err
		}
		out, err = s.obterBoletoResumo(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) EventosBoleto(ctx context.Context, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, "financeiro.boletos.ver"); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.ExigirExiste(ctx, tx, "boletos", id, "Boleto"); err != nil {
			return err
		}
		if err := exigirLojaDoBoleto(ctx, tx, id); err != nil {
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, "boleto", id)
		return err
	})
	return out, err
}

// ---------- Recebimentos que podem virar boleto ----------

type FiltroBoletoElegiveis struct {
	Q       string `query:"q" doc:"Descrição, cliente ou nº do lançamento"`
	LojaID  string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	De      string `query:"de" doc:"Vencimento inicial (AAAA-MM-DD)"`
	Ate     string `query:"ate" doc:"Vencimento final (AAAA-MM-DD)"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"500"`
}

type BoletoElegivel struct {
	LancamentoResumo
	Aviso string `json:"aviso" doc:"Impedimentos para gerar o boleto (cliente sem CPF/CNPJ, forma sem configuração). Vazio: pode ser gerado"`
}

type PaginaBoletoElegiveis struct {
	Items   []BoletoElegivel `json:"items"`
	Total   int              `json:"total"`
	Page    int              `json:"page"`
	PerPage int              `json:"per_page"`
}

func (s *Service) ElegiveisBoleto(ctx context.Context, fl FiltroBoletoElegiveis) (PaginaBoletoElegiveis, error) {
	if err := perms.Require(ctx, "financeiro.boletos.criar|financeiro.boletos.ver"); err != nil {
		return PaginaBoletoElegiveis{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaBoletoElegiveis{Items: []BoletoElegivel{}, Page: page, PerPage: per}
	f := apperr.Fields{}
	c := db.NovasCondicoes("l.deleted_at IS NULL", "l.tipo = 'receber'", "l.cancelado_em IS NULL", "l.transferencia_id IS NULL", "fp.emite_boleto", "NOT s.quitado",
		"l.valor + l.juros - l.desconto - l.valor_pago > 0",
		"NOT EXISTS (SELECT 1 FROM boletos b WHERE b.lancamento_id = l.id AND b.situacao NOT IN ('cancelado','rejeitado'))")
	lojas, filtrar, err := s.lojasDoFiltro(ctx, fl.LojaID)
	if err != nil {
		return out, err
	}
	if filtrar {
		c.Add("l.loja_id = ANY(?)", lojas)
	}
	if d := num.Data(f, "de", fl.De, false); d != nil {
		c.Add("l.vencimento >= ?", *d)
	}
	if d := num.Data(f, "ate", fl.Ate, false); d != nil {
		c.Add("l.vencimento <= ?", *d)
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := c.Buscar(ctx, tx, "lancamentos l LEFT JOIN pessoas p ON p.id = l.pessoa_id", busca.Colunas{
			Texto: []string{"l.descricao", "coalesce(p.razao_social, p.nome, '')"}, Exato: []string{"l.numero::text"}}, fl.Q); err != nil {
			return err
		}
		cond := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) `+lancFrom+` WHERE `+cond, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, lancSelect()+` WHERE `+cond+` ORDER BY l.vencimento, l.numero`+limite, c.Args...)
		if err != nil {
			return err
		}
		linhas, err := pgx.CollectRows(rows, lerLinha)
		if err != nil {
			return err
		}
		configs := map[uuid.UUID]*configBoleto{}
		for _, x := range linhas {
			el := BoletoElegivel{LancamentoResumo: x.resumo()}
			cfg, visto := configs[x.FormaID]
			if !visto {
				if cfg, err = carregarConfigBoleto(ctx, tx, x.FormaID); err != nil {
					return err
				}
				configs[x.FormaID] = cfg
			}
			switch {
			case cfg == nil:
				el.Aviso = "A forma de pagamento ainda não tem a configuração do boleto."
			case x.PessoaID == nil:
				el.Aviso = "Informe o cliente no lançamento."
			default:
				var doc *string
				if err := tx.QueryRow(ctx, `SELECT documento FROM pessoas WHERE id = $1`, *x.PessoaID).Scan(&doc); err != nil {
					return err
				}
				switch d := br.Doc(num.Str(doc)); {
				case !br.ValidDoc(d):
					el.Aviso = "O cliente precisa de CPF ou CNPJ válido."
				case temLetras(d):
					el.Aviso = msgClienteComLetras
				}
			}
			out.Items = append(out.Items, el)
		}
		return nil
	})
	return out, err
}

// boletoAtivoImpede recusa cancelar, excluir ou mudar a cobrança de um lançamento que ainda tem boleto em aberto no
// banco: o cliente poderia pagá-lo. Cancele o boleto antes.
func boletoAtivoImpede(ctx context.Context, tx pgx.Tx, lancamentoID uuid.UUID, acao string) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM boletos WHERE lancamento_id = $1 AND situacao IN ('nao_enviado','enviado','protestado','pendente_confirmacao')`, lancamentoID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return apperr.Conflict("Este lançamento tem boleto em aberto. Cancele o boleto (Financeiro › Boletos emitidos) antes de " + acao + ".")
	}
	return nil
}
