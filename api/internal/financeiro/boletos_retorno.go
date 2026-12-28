package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Retorno: o arquivo que o banco devolve. O Nitrous lê, casa cada ocorrência com o boleto pelo nosso número e mostra
// a conferência. Nada é baixado na leitura: a baixa acontece quando o usuário confirma, pela mesma regra de baixa do
// Financeiro (registrarBaixa). O hash do arquivo é único por empresa e o boleto pago não baixa de novo, de modo que
// reimportar o mesmo retorno nunca baixa duas vezes.

const MaxTamanhoRetorno = 5 << 20

type BoletoRetornoItem struct {
	ID               uuid.UUID  `json:"id"`
	Ordem            int        `json:"ordem"`
	Linha            int        `json:"linha" doc:"Linha do arquivo"`
	NossoNumero      string     `json:"nosso_numero" doc:"Como veio no arquivo"`
	SeuNumero        string     `json:"seu_numero"`
	Codigo           string     `json:"codigo" doc:"Código da ocorrência do banco"`
	Tipo             string     `json:"tipo" enum:"confirmada,rejeitada,liquidada,baixada,protestada,outra"`
	Descricao        string     `json:"descricao"`
	Motivo           string     `json:"motivo"`
	DataOcorrencia   string     `json:"data_ocorrencia"`
	DataCredito      string     `json:"data_credito"`
	Vencimento       string     `json:"vencimento"`
	ValorTitulo      string     `json:"valor_titulo"`
	ValorPago        string     `json:"valor_pago"`
	Juros            string     `json:"juros" doc:"Juros, multa e encargos pagos"`
	Desconto         string     `json:"desconto" doc:"Desconto e abatimento concedidos"`
	Tarifa           string     `json:"tarifa"`
	BoletoID         *uuid.UUID `json:"boleto_id"`
	BoletoNosso      string     `json:"boleto_nosso_numero"`
	BoletoSituacao   string     `json:"boleto_situacao" enum:"nao_enviado,enviado,pago,cancelado,protestado,rejeitado,pendente_confirmacao,"`
	BoletoValor      string     `json:"boleto_valor"`
	LancamentoID     *uuid.UUID `json:"lancamento_id"`
	LancamentoNumero int64      `json:"lancamento_numero"`
	Cliente          string     `json:"cliente"`
	Saldo            string     `json:"saldo" doc:"Saldo em aberto do lançamento agora"`
	Resultado        string     `json:"resultado" enum:"pendente,baixado,atualizado,ignorado,nao_encontrado,ja_baixado,erro"`
	Mensagem         string     `json:"mensagem"`
	Acao             string     `json:"acao" enum:"baixar,atualizar,nenhuma" doc:"Ação que a confirmação executa nesta linha"`
	Aviso            string     `json:"aviso"`
	Diferenca        string     `json:"diferenca" doc:"Valor pago pelo cliente menos (saldo + juros - desconto). Negativo: baixa parcial, o restante continua em aberto. Positivo: exige conferência"`
	BaixaID          *uuid.UUID `json:"baixa_id"`
}

type BoletoRetornoResumo struct {
	ID            uuid.UUID  `json:"id"`
	ArquivoNome   string     `json:"arquivo_nome"`
	FormaNome     string     `json:"forma_nome"`
	Banco         string     `json:"banco"`
	BancoNome     string     `json:"banco_nome"`
	Formato       string     `json:"formato" enum:"cnab240,cnab400"`
	NumeroArquivo int        `json:"numero_arquivo"`
	DataArquivo   string     `json:"data_arquivo"`
	Empresa       string     `json:"empresa"`
	Status        string     `json:"status" enum:"conferencia,processado"`
	Ocorrencias   int        `json:"ocorrencias"`
	Baixados      int        `json:"baixados"`
	Atualizados   int        `json:"atualizados"`
	Pendentes     int        `json:"pendentes" doc:"Pagamentos ainda por baixar"`
	AtorNome      string     `json:"ator_nome"`
	CriadoEm      time.Time  `json:"criado_em"`
	ProcessadoEm  *time.Time `json:"processado_em"`
	ReimportadoDe *uuid.UUID `json:"reimportado_de" doc:"Preenchido quando o mesmo arquivo já tinha sido lido: devolve a conferência existente"`
}

type BoletoRetorno struct {
	BoletoRetornoResumo
	Itens []BoletoRetornoItem `json:"itens"`
	Aviso string              `json:"aviso"`
}

type PaginaBoletoRetornos struct {
	Items   []BoletoRetornoResumo `json:"items"`
	Total   int                   `json:"total"`
	Page    int                   `json:"page"`
	PerPage int                   `json:"per_page"`
}

type BoletoRetornoAplicarItem struct {
	ID       uuid.UUID `json:"id" doc:"Id da linha do retorno"`
	Baixar   bool      `json:"baixar" doc:"Dar baixa neste pagamento. Linhas de pagamento fora da lista continuam pendentes"`
	Data     string    `json:"data,omitempty" required:"false" doc:"Data do pagamento (AAAA-MM-DD). Vazio: a do arquivo"`
	Juros    string    `json:"juros,omitempty" required:"false" doc:"Vazio: o do arquivo"`
	Desconto string    `json:"desconto,omitempty" required:"false" doc:"Vazio: o do arquivo"`
	Tarifa   string    `json:"tarifa,omitempty" required:"false" doc:"Vazio: a do arquivo"`
}

type BoletoRetornoAplicarInput struct {
	Itens []BoletoRetornoAplicarItem `json:"itens" maxItems:"2000" doc:"Os pagamentos a baixar, com os valores conferidos. Confirmações, rejeições e baixas do banco são aplicadas sempre"`
}

// asciiSeguro troca bytes fora do ASCII por '?' (os arquivos dos bancos são de 1 byte por caractere, e as posições
// dos campos não podem mudar) e NUL por branco.
func asciiSeguro(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		switch {
		case c == 0:
			out[i] = ' '
		case c >= 0x80:
			out[i] = '?'
		default:
			out[i] = c
		}
	}
	return out
}

func (s *Service) ImportarRetorno(ctx context.Context, formaID uuid.UUID, nome string, conteudo []byte) (BoletoRetorno, error) {
	if err := perms.Require(ctx, "financeiro.boletos.importar"); err != nil {
		return BoletoRetorno{}, err
	}
	if len(conteudo) == 0 {
		return BoletoRetorno{}, apperr.Invalid(map[string]string{"arquivo": "O arquivo está vazio."})
	}
	if len(conteudo) > MaxTamanhoRetorno {
		return BoletoRetorno{}, apperr.Invalid(map[string]string{"arquivo": "O arquivo excede 5 MB."})
	}
	hash := token.HashHexDe(conteudo)
	arquivoASCII := asciiSeguro(conteudo)
	var out BoletoRetorno
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := carregarConfigBoleto(ctx, tx, formaID)
		if err != nil {
			return err
		}
		if cfg == nil {
			return apperr.Invalid(map[string]string{"forma_pagamento_id": "Escolha uma forma de pagamento configurada para boletos."})
		}
		lay, err := cnab.Obter(cfg.Banco, cfg.Formato)
		if err != nil {
			return apperr.Conflict(err.Error() + ".")
		}
		// o mesmo arquivo: já processado não entra de novo; em conferência, continua de onde parou.
		// O bloqueio faz duas leituras simultâneas do mesmo arquivo esperarem uma pela outra.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || $1, 0))`, hash); err != nil {
			return err
		}
		var antigoID uuid.UUID
		var status string
		var quando *time.Time
		err = tx.QueryRow(ctx, `SELECT id, status, processado_em FROM boleto_retornos WHERE sha256 = $1`, hash).Scan(&antigoID, &status, &quando)
		if err == nil {
			if status == "processado" {
				data := ""
				if quando != nil {
					data = " em " + br.DataHoraBREm(*quando)
				}
				return apperr.Conflict("Este arquivo já foi importado" + data + ": os boletos dele já foram baixados.")
			}
			out, err = obterRetorno(ctx, tx, antigoID)
			if err == nil {
				out.ReimportadoDe = &antigoID
			}
			return err
		} else if err != pgx.ErrNoRows {
			return err
		}
		ret, err := lay.LerRetorno(arquivoASCII)
		if err != nil {
			return apperr.Invalid(map[string]string{"arquivo": "Não foi possível ler o arquivo: " + err.Error() + "."})
		}
		if len(ret.Registros) == 0 {
			return apperr.Invalid(map[string]string{"arquivo": "O arquivo não tem nenhuma ocorrência de boleto."})
		}
		conta, err := carregarContaBoleto(ctx, tx, cfg.ContaID)
		if err != nil {
			return err
		}
		lojaNome, lojaCNPJ, err := carregarLojaBoleto(ctx, tx, authctx.Atual(ctx).LojaID)
		if err != nil {
			return err
		}
		ced := cedenteBoleto(*cfg, conta, lojaNome, lojaCNPJ)
		if err := cnab.ConferirCedente(ret, ced); err != nil {
			return apperr.Invalid(map[string]string{"arquivo": "Não foi possível ler o arquivo: " + err.Error() + "."})
		}
		escopo := ced.Escopo(cfg.Banco)

		id := uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		nome = texto.LimitarBytes(nome, 200)
		if strings.TrimSpace(nome) == "" {
			nome = "retorno.ret"
		}
		var dataArq *time.Time
		if !ret.Data.IsZero() {
			dataArq = &ret.Data
		}
		if _, err := tx.Exec(ctx, `INSERT INTO boleto_retornos (id, tenant_id, loja_id, forma_pagamento_id, banco, formato, arquivo_nome, sha256, conteudo, numero_arquivo, data_arquivo, empresa, ator_nome, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			id, authctx.Atual(ctx).LojaID, formaID, cfg.Banco, cfg.Formato, nome, hash, string(arquivoASCII), ret.Numero, dataArq, ret.Empresa, authctx.Atual(ctx).Nome, criador); err != nil {
			return err
		}
		for i, r := range ret.Registros {
			var boletoID *uuid.UUID
			resultado, msg := "pendente", ""
			var bid, bloja uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id, loja_id FROM boletos WHERE escopo = $1 AND nosso_chave = $2`, escopo, lay.ChaveNosso(r.NossoNumero)).Scan(&bid, &bloja)
			switch {
			case err == nil:
				if e := perms.RequireLoja(ctx, tx, bloja); e != nil {
					if !lojaRecusada(e) {
						return e
					}
					resultado, msg = "erro", "Boleto de uma loja a que você não tem acesso: este item não foi lido."
					break
				}
				boletoID = &bid
			case err == pgx.ErrNoRows:
				resultado, msg = "nao_encontrado", "Nosso número sem boleto nesta empresa e neste convênio."
			default:
				return err
			}
			if r.Tipo == cnab.OcOutra && resultado == "pendente" {
				resultado, msg = "ignorado", "Ocorrência sem efeito no Nitrous."
			}
			if _, err := tx.Exec(ctx, `INSERT INTO boleto_retorno_itens (id, tenant_id, retorno_id, ordem, linha, nosso_numero, seu_numero, codigo, tipo, descricao, motivo,
					data_ocorrencia, data_credito, vencimento, valor_titulo, valor_pago, juros, desconto, abatimento, tarifa, boleto_id, resultado, mensagem)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`,
				uuid.Must(uuid.NewV7()), id, i+1, r.Linha, r.NossoNumero, r.SeuNumero, r.Codigo, string(r.Tipo), r.Descricao, r.Motivo,
				num.TempoOuNil(r.DataOcorrencia), num.TempoOuNil(r.DataCredito), num.TempoOuNil(r.Vencimento), r.ValorTitulo, r.ValorPago, r.Juros, r.Desconto, r.Abatimento, r.Tarifa, boletoID, resultado, msg); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "boleto_retorno", id, "importado", map[string]any{"arquivo": nome, "ocorrencias": len(ret.Registros)}); err != nil {
			return err
		}
		out, err = obterRetorno(ctx, tx, id)
		return err
	})
	return out, err
}

const retornoCols = `r.id, r.arquivo_nome, fp.nome, r.banco, r.formato, r.numero_arquivo, r.data_arquivo, r.empresa, r.status,
	(SELECT count(*) FROM boleto_retorno_itens i WHERE i.retorno_id = r.id),
	(SELECT count(*) FROM boleto_retorno_itens i WHERE i.retorno_id = r.id AND i.resultado = 'baixado'),
	(SELECT count(*) FROM boleto_retorno_itens i WHERE i.retorno_id = r.id AND i.resultado = 'atualizado'),
	(SELECT count(*) FROM boleto_retorno_itens i WHERE i.retorno_id = r.id AND i.resultado = 'pendente'),
	coalesce(r.ator_nome, ''), r.created_at, r.processado_em`

func lerRetornoResumo(r pgx.CollectableRow) (BoletoRetornoResumo, error) {
	var x BoletoRetornoResumo
	var data *time.Time
	err := r.Scan(&x.ID, &x.ArquivoNome, &x.FormaNome, &x.Banco, &x.Formato, &x.NumeroArquivo, &data, &x.Empresa, &x.Status, &x.Ocorrencias, &x.Baixados, &x.Atualizados, &x.Pendentes,
		&x.AtorNome, &x.CriadoEm, &x.ProcessadoEm)
	x.DataArquivo, x.BancoNome = num.DStr(data), nomeBanco(x.Banco)
	return x, err
}

// lojaRecusada diz se o erro é a recusa de loja sem acesso (403).
func lojaRecusada(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindForbidden
}

// exigirLojaDoRetorno recusa o retorno de uma loja a que o usuário não tem acesso (retorno que não existe passa: quem chama dá o 404).
func exigirLojaDoRetorno(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM boleto_retornos WHERE id = $1`, id).Scan(&loja); err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return perms.RequireLoja(ctx, tx, loja)
}

func obterRetorno(ctx context.Context, tx pgx.Tx, id uuid.UUID) (BoletoRetorno, error) {
	var out BoletoRetorno
	rows, err := tx.Query(ctx, `SELECT `+retornoCols+` FROM boleto_retornos r JOIN formas_pagamento fp ON fp.id = r.forma_pagamento_id WHERE r.id = $1`, id)
	if err != nil {
		return out, err
	}
	out.BoletoRetornoResumo, err = pgx.CollectExactlyOneRow(rows, lerRetornoResumo)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Retorno")
	}
	if err != nil {
		return out, err
	}
	if err := exigirLojaDoRetorno(ctx, tx, id); err != nil {
		return out, err
	}
	ir, err := tx.Query(ctx, `SELECT i.id, i.ordem, i.linha, i.nosso_numero, i.seu_numero, i.codigo, i.tipo, i.descricao, i.motivo, i.data_ocorrencia, i.data_credito, i.vencimento,
			i.valor_titulo, i.valor_pago, i.juros, i.desconto, i.abatimento, i.tarifa, i.boleto_id, i.resultado, i.mensagem, i.baixa_id,
			coalesce(b.nosso_impresso, ''), coalesce(b.situacao, ''), coalesce(b.valor, 0), b.lancamento_id, coalesce(l.numero, 0), coalesce(p.razao_social, p.nome, ''),
			coalesce(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0), 0), coalesce(l.cancelado_em IS NOT NULL, false)
		FROM boleto_retorno_itens i LEFT JOIN boletos b ON b.id = i.boleto_id LEFT JOIN lancamentos l ON l.id = b.lancamento_id LEFT JOIN pessoas p ON p.id = l.pessoa_id
		WHERE i.retorno_id = $1 ORDER BY i.ordem`, id)
	if err != nil {
		return out, err
	}
	out.Itens, err = pgx.CollectRows(ir, func(r pgx.CollectableRow) (BoletoRetornoItem, error) {
		var it BoletoRetornoItem
		var dOc, dCr, dVenc *time.Time
		var vt, vp, jr, ds, ab, tf, bv, saldo decimal.Decimal
		var cancelado bool
		err := r.Scan(&it.ID, &it.Ordem, &it.Linha, &it.NossoNumero, &it.SeuNumero, &it.Codigo, &it.Tipo, &it.Descricao, &it.Motivo, &dOc, &dCr, &dVenc,
			&vt, &vp, &jr, &ds, &ab, &tf, &it.BoletoID, &it.Resultado, &it.Mensagem, &it.BaixaID,
			&it.BoletoNosso, &it.BoletoSituacao, &bv, &it.LancamentoID, &it.LancamentoNumero, &it.Cliente, &saldo, &cancelado)
		it.DataOcorrencia, it.DataCredito, it.Vencimento = num.DStr(dOc), num.DStr(dCr), num.DStr(dVenc)
		it.ValorTitulo, it.ValorPago, it.Juros, it.Desconto, it.Tarifa = num.S2(vt), num.S2(vp), num.S2(jr), num.S2(ds.Add(ab)), num.S2(tf)
		it.BoletoValor, it.Saldo = num.S2(bv), num.S2(saldo)
		it.Acao, it.Aviso = acaoDoItem(it, cancelado, saldo, bv, vt)
		it.Diferenca = num.S2(vp.Sub(saldo.Add(jr).Sub(ds.Add(ab))))
		if it.Acao != "baixar" {
			it.Diferenca = "0.00"
		}
		return it, err
	})
	if err != nil {
		return out, err
	}
	for _, b := range cnab.Catalogo() {
		if b.Codigo == out.Banco && !b.Homologado {
			out.Aviso = "Layout ainda sem homologação com arquivo real: confira cada linha antes de baixar."
		}
	}
	return out, nil
}

// acaoDoItem diz o que a confirmação faria com a linha agora, e o aviso que acompanha.
func acaoDoItem(it BoletoRetornoItem, lancCancelado bool, saldo, valorBoleto, valorTitulo decimal.Decimal) (acao, aviso string) {
	if it.Resultado != "pendente" {
		return "nenhuma", ""
	}
	if it.BoletoID == nil {
		return "nenhuma", "Boleto não encontrado."
	}
	switch it.Tipo {
	case "liquidada":
		switch {
		case it.BoletoSituacao == BoletoPago:
			return "nenhuma", "Este boleto já foi baixado."
		case lancCancelado:
			return "nenhuma", "O lançamento foi cancelado: não é possível registrar a baixa."
		case saldo.Sign() <= 0:
			return "atualizar", "O lançamento já estava quitado: apenas marca o boleto como pago."
		case !valorTitulo.IsZero() && !valorTitulo.Equal(valorBoleto):
			return "baixar", "O banco informou valor " + num.S2(valorTitulo) + ", e o boleto foi emitido com " + num.S2(valorBoleto) + "."
		case !saldo.Equal(valorBoleto):
			return "baixar", "O saldo do lançamento (" + num.S2(saldo) + ") foi alterado após a emissão do boleto (" + num.S2(valorBoleto) + ")."
		}
		return "baixar", ""
	case "outra":
		return "nenhuma", ""
	}
	return "atualizar", ""
}

func (s *Service) ObterRetorno(ctx context.Context, id uuid.UUID) (BoletoRetorno, error) {
	if err := perms.Require(ctx, "financeiro.boletos.importar|financeiro.boletos.ver"); err != nil {
		return BoletoRetorno{}, err
	}
	var out BoletoRetorno
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterRetorno(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ListarRetornos(ctx context.Context, page, per int, lojaID string) (PaginaBoletoRetornos, error) {
	if err := perms.Require(ctx, "financeiro.boletos.importar|financeiro.boletos.ver"); err != nil {
		return PaginaBoletoRetornos{}, err
	}
	j := s.db.Janela(ctx, page, per, 200)
	page, per = j.Page, j.Per
	out := PaginaBoletoRetornos{Items: []BoletoRetornoResumo{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		all := !filtrar
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boleto_retornos WHERE $1 OR loja_id = ANY($2)`, all, lojas).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+retornoCols+` FROM boleto_retornos r JOIN formas_pagamento fp ON fp.id = r.forma_pagamento_id
			WHERE $1 OR r.loja_id = ANY($2) ORDER BY r.created_at DESC`+j.SQL(), all, lojas)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerRetornoResumo)
		return err
	})
	if out.Items == nil {
		out.Items = []BoletoRetornoResumo{}
	}
	return out, err
}

// DescartarRetorno apaga uma conferência que ainda não baixou nada (o arquivo pode ser lido de novo depois).
func (s *Service) DescartarRetorno(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.boletos.importar"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoRetorno(ctx, tx, id); err != nil {
			return err
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM boleto_retornos WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Retorno")
			}
			return err
		}
		var aplicados int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boleto_retorno_itens WHERE retorno_id = $1 AND resultado IN ('baixado','atualizado','ja_baixado')`, id).Scan(&aplicados); err != nil {
			return err
		}
		if status != "conferencia" || aplicados > 0 {
			return apperr.Conflict("Este retorno já foi aplicado e permanece no histórico.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM boleto_retornos WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "boleto_retorno", id, "descartado", nil)
	})
}

type itemRetornoDB struct {
	id                                      uuid.UUID
	tipo, resultado, codigo, descricao, mot string
	boletoID                                *uuid.UUID
	dOc, dCr                                *time.Time
	vp, juros, desconto, abat, tarifa       decimal.Decimal
}

func (s *Service) AplicarRetorno(ctx context.Context, id uuid.UUID, in BoletoRetornoAplicarInput) (BoletoRetorno, error) {
	if err := perms.Require(ctx, "financeiro.boletos.importar"); err != nil {
		return BoletoRetorno{}, err
	}
	if err := perms.Require(ctx, "financeiro.baixar"); err != nil {
		return BoletoRetorno{}, err
	}
	sel := map[uuid.UUID]BoletoRetornoAplicarItem{}
	for _, it := range in.Itens {
		sel[it.ID] = it
	}
	var out BoletoRetorno
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoRetorno(ctx, tx, id); err != nil {
			return err
		}
		var nome, status, banco string
		if err := tx.QueryRow(ctx, `SELECT arquivo_nome, status, banco FROM boleto_retornos WHERE id = $1 FOR UPDATE`, id).Scan(&nome, &status, &banco); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Retorno")
			}
			return err
		}
		if status == "processado" {
			return apperr.Conflict("Este retorno já foi processado: não há baixas pendentes nele.")
		}
		rows, err := tx.Query(ctx, `SELECT id, tipo, resultado, codigo, descricao, motivo, boleto_id, data_ocorrencia, data_credito, valor_pago, juros, desconto, abatimento, tarifa
			FROM boleto_retorno_itens WHERE retorno_id = $1 ORDER BY ordem`, id)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (itemRetornoDB, error) {
			var x itemRetornoDB
			err := r.Scan(&x.id, &x.tipo, &x.resultado, &x.codigo, &x.descricao, &x.mot, &x.boletoID, &x.dOc, &x.dCr, &x.vp, &x.juros, &x.desconto, &x.abat, &x.tarifa)
			return x, err
		})
		if err != nil {
			return err
		}
		// pagamentos só com o OK do usuário; confirmações, rejeições e baixas do banco sempre
		for _, x := range itens {
			if x.resultado != "pendente" || x.boletoID == nil {
				continue
			}
			var res, msg string
			var baixaID *uuid.UUID
			// boleto de loja sem acesso vira item com erro; o resto do arquivo segue
			var bloja uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT loja_id FROM boletos WHERE id = $1`, *x.boletoID).Scan(&bloja); err != nil {
				return err
			}
			if e := perms.RequireLoja(ctx, tx, bloja); e != nil {
				if !lojaRecusada(e) {
					return e
				}
				if _, err := tx.Exec(ctx, `UPDATE boleto_retorno_itens SET resultado = 'erro', mensagem = $2 WHERE id = $1`, x.id, "Boleto de uma loja a que você não tem acesso: nada foi feito."); err != nil {
					return err
				}
				continue
			}
			if x.tipo == "liquidada" {
				pedido, escolhido := sel[x.id]
				if !escolhido || !pedido.Baixar {
					continue // continua pendente
				}
				res, msg, baixaID, err = baixarPorRetorno(ctx, tx, nome, x, pedido, cnab.LiquidacaoParcial(banco, x.codigo))
				if err != nil {
					return err
				}
			} else {
				res, msg, err = atualizarBoletoPorRetorno(ctx, tx, x)
				if err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE boleto_retorno_itens SET resultado = $2, mensagem = $3, baixa_id = $4 WHERE id = $1`, x.id, res, msg, baixaID); err != nil {
				return err
			}
		}
		var pendentes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boleto_retorno_itens WHERE retorno_id = $1 AND resultado = 'pendente'`, id).Scan(&pendentes); err != nil {
			return err
		}
		if pendentes == 0 {
			if _, err := tx.Exec(ctx, `UPDATE boleto_retornos SET status = 'processado', processado_em = now() WHERE id = $1`, id); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "boleto_retorno", id, "aplicado", map[string]any{"pendentes": pendentes}); err != nil {
			return err
		}
		out, err = obterRetorno(ctx, tx, id)
		return err
	})
	return out, err
}

// baixarPorRetorno dá baixa no lançamento do boleto pelo service de baixa do Financeiro. O que quita o saldo é o que o
// banco recebeu, tirando os juros e devolvendo o desconto: abaixo do saldo é baixa parcial, o boleto fica pago e o
// resto continua em aberto. Na liquidação parcial em que o banco mantém o título (parcialNoBanco), o boleto continua
// registrado pelo restante e o próximo pagamento ainda é baixado. Cada baixa roda num savepoint: se o Financeiro recusar (situação bloqueada, valor
// inválido), só esta linha vira erro.
func baixarPorRetorno(ctx context.Context, tx pgx.Tx, arquivo string, x itemRetornoDB, pedido BoletoRetornoAplicarItem, parcialNoBanco bool) (resultado, msg string, baixaID *uuid.UUID, err error) {
	var lancID, formaID, contaID uuid.UUID
	var situacao, impresso string
	if err = tx.QueryRow(ctx, `SELECT lancamento_id, forma_pagamento_id, conta_bancaria_id, situacao, nosso_impresso FROM boletos WHERE id = $1 FOR UPDATE`, *x.boletoID).
		Scan(&lancID, &formaID, &contaID, &situacao, &impresso); err != nil {
		return
	}
	if situacao == BoletoPago {
		return "ja_baixado", "Este boleto já tinha sido baixado: nada foi feito novamente.", nil, nil
	}
	f := apperr.Fields{}
	data := br.HojeData()
	switch {
	case strings.TrimSpace(pedido.Data) != "":
		if d := num.Data(f, "data", pedido.Data, false); d != nil {
			data = *d
		}
	case x.dOc != nil:
		data = *x.dOc
	case x.dCr != nil:
		data = *x.dCr
	}
	juros, desconto, tarifa := x.juros, x.desconto.Add(x.abat), x.tarifa
	if strings.TrimSpace(pedido.Juros) != "" {
		juros = num.Moeda(f, "juros", pedido.Juros)
	}
	if strings.TrimSpace(pedido.Desconto) != "" {
		desconto = num.Moeda(f, "desconto", pedido.Desconto)
	}
	if strings.TrimSpace(pedido.Tarifa) != "" {
		tarifa = num.Moeda(f, "tarifa", pedido.Tarifa)
	}
	if e := f.Err(); e != nil {
		return "erro", mensagemDe(e), nil, nil
	}
	lanc, err := carregar(ctx, tx, Receber, lancID, true)
	if err != nil {
		return
	}
	pagoEm := data
	marcar := func() error {
		_, e := tx.Exec(ctx, `UPDATE boletos SET situacao = 'pago', pago_em = $2, valor_pago = $3, instrucao = NULL, updated_at = now() WHERE id = $1`, *x.boletoID, pagoEm, x.vp)
		return e
	}
	switch {
	case lanc.CanceladoEm != nil:
		return "erro", "O lançamento foi cancelado: não é possível registrar a baixa.", nil, nil
	case lanc.saldo().Sign() <= 0:
		if err = marcar(); err != nil {
			return
		}
		return "ja_baixado", "O lançamento já estava quitado: o boleto foi marcado como pago, sem nova baixa.", nil, nil
	}
	valor := decimal.Min(lanc.saldo(), x.vp.Sub(juros).Add(desconto))
	if !valor.IsPositive() {
		return "erro", "O valor pago não cobre os juros informados: confira a linha.", nil, nil
	}
	falta := lanc.saldo().Sub(valor)
	obs := fmt.Sprintf("Boleto %s (retorno %s)", impresso, arquivo)
	var bid uuid.UUID
	e := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
		var err error
		bid, err = registrarBaixa(ctx, sp, lanc, valoresBaixa{data: data, valor: valor, juros: juros, desconto: desconto, tarifa: tarifa, forma: &formaID, conta: &contaID, obs: obs})
		return err
	})
	if e != nil {
		if ae, ok := apperr.As(e); ok && !db.FalhaDoSavepoint(e) {
			return "erro", mensagemDe(ae), nil, nil
		}
		return "", "", nil, e
	}
	if parcialNoBanco && falta.IsPositive() {
		if err = audit.Log(ctx, tx, "boleto", *x.boletoID, "pago_parcial", map[string]any{"retorno": arquivo, "data": data.Format("2006-01-02"), "valor_pago": num.S2(x.vp), "baixa_id": bid}); err != nil {
			return
		}
		return "baixado", "Liquidação parcial: ficam " + br.Reais(falta) + " em aberto, e o boleto continua registrado no banco pelo restante.", &bid, nil
	}
	if err = marcar(); err != nil {
		return
	}
	if err = audit.Log(ctx, tx, "boleto", *x.boletoID, "pago", map[string]any{"retorno": arquivo, "data": data.Format("2006-01-02"), "valor_pago": num.S2(x.vp), "baixa_id": bid, "parcial": falta.IsPositive()}); err != nil {
		return
	}
	if falta.IsPositive() {
		msg = "Baixa parcial: ficam " + br.Reais(falta) + " em aberto no recebimento."
	}
	return "baixado", msg, &bid, nil
}

// reabrirBoletosDasBaixas volta para "enviado" os boletos pagos por estas baixas, quando elas são estornadas: o título
// continua registrado no banco, e o estorno diz que o pagamento não vale.
func reabrirBoletosDasBaixas(ctx context.Context, tx pgx.Tx, baixas []uuid.UUID) error {
	rows, err := tx.Query(ctx, `UPDATE boletos SET situacao = 'enviado', pago_em = NULL, valor_pago = NULL, updated_at = now()
		WHERE situacao = 'pago' AND id IN (SELECT boleto_id FROM boleto_retorno_itens WHERE baixa_id = ANY($1) AND boleto_id IS NOT NULL) RETURNING id`, baixas)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := audit.Log(ctx, tx, "boleto", id, "pagamento_estornado", nil); err != nil {
			return err
		}
	}
	return nil
}

func mensagemDe(err error) string {
	if e, ok := apperr.As(err); ok {
		for _, m := range e.Fields {
			return m
		}
		return e.Msg
	}
	return err.Error()
}

// atualizarBoletoPorRetorno aplica ao boleto o que o banco informou (confirmação, rejeição, baixa, protesto).
func atualizarBoletoPorRetorno(ctx context.Context, tx pgx.Tx, x itemRetornoDB) (resultado, msg string, err error) {
	var situacao string
	if err = tx.QueryRow(ctx, `SELECT situacao FROM boletos WHERE id = $1 FOR UPDATE`, *x.boletoID).Scan(&situacao); err != nil {
		return
	}
	quando := br.HojeData()
	if x.dOc != nil {
		quando = *x.dOc
	}
	var q string
	var args []any
	switch x.tipo {
	case "confirmada":
		if situacao != BoletoNaoEnviado && situacao != BoletoEnviado {
			return "ignorado", "Boleto " + situacao + ": confirmação sem efeito.", nil
		}
		q, args = `UPDATE boletos SET situacao = 'enviado', enviado_em = coalesce(enviado_em, now()), confirmado_em = $2, motivo = '', updated_at = now() WHERE id = $1`, []any{quando}
	case "rejeitada":
		if situacao != BoletoNaoEnviado && situacao != BoletoEnviado {
			return "ignorado", "Boleto " + situacao + ": rejeição sem efeito.", nil
		}
		motivo := strings.TrimSpace(x.mot)
		if motivo == "" {
			motivo = x.descricao
		}
		q, args = `UPDATE boletos SET situacao = 'rejeitado', motivo = $2, updated_at = now() WHERE id = $1`, []any{motivo}
		msg = "Rejeitado pelo banco" + map[bool]string{true: ": " + motivo, false: ""}[motivo != ""]
	case "baixada":
		if situacao == BoletoPago || situacao == BoletoRejeitado || situacao == BoletoCancelado {
			return "ignorado", "Boleto " + situacao + ": baixa do banco sem efeito.", nil
		}
		q = `UPDATE boletos SET situacao = 'cancelado', instrucao = NULL, updated_at = now() WHERE id = $1`
	case "protestada":
		if situacao != BoletoEnviado {
			return "ignorado", "Boleto " + situacao + ": protesto sem efeito.", nil
		}
		q = `UPDATE boletos SET situacao = 'protestado', instrucao = NULL, updated_at = now() WHERE id = $1`
	default:
		return "ignorado", "Ocorrência sem efeito no Nitrous.", nil
	}
	if _, err = tx.Exec(ctx, q, append([]any{*x.boletoID}, args...)...); err != nil {
		return
	}
	if err = audit.Log(ctx, tx, "boleto", *x.boletoID, "retorno_"+x.tipo, map[string]any{"codigo": x.codigo, "descricao": x.descricao}); err != nil {
		return
	}
	return "atualizado", msg, nil
}
