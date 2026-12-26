package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// Remessa: o arquivo que leva ao banco os boletos para registro. O usuário filtra os boletos, marca os que entram
// e gera o arquivo; o Nitrous guarda o arquivo e o que entrou nele. Boletos novos vão como entrada; os cancelados
// ou com protesto pedido vão como baixa e protesto, uma vez só.

type BoletoRemessaInput struct {
	FormaPagamentoID uuid.UUID   `json:"forma_pagamento_id" doc:"A forma define o banco, o layout e o convênio. Todos os boletos da remessa são desta forma"`
	BoletoIDs        []uuid.UUID `json:"boleto_ids" minItems:"1" maxItems:"500"`
}

type BoletoRemessaItem struct {
	BoletoID         uuid.UUID `json:"boleto_id"`
	LancamentoNumero int64     `json:"lancamento_numero"`
	NossoNumero      string    `json:"nosso_numero"`
	Movimento        string    `json:"movimento" enum:"entrada,baixa,protesto"`
	Cliente          string    `json:"cliente"`
	Vencimento       string    `json:"vencimento"`
	Valor            string    `json:"valor"`
}

type BoletoRemessa struct {
	ID          uuid.UUID `json:"id"`
	Numero      int       `json:"numero" doc:"Sequencial do arquivo (NSA) no convênio"`
	ArquivoNome string    `json:"arquivo_nome"`
	FormaNome   string    `json:"forma_nome"`
	Banco       string    `json:"banco"`
	BancoNome   string    `json:"banco_nome"`
	Formato     string    `json:"formato" enum:"cnab240,cnab400"`
	Quantidade  int       `json:"quantidade"`
	ValorTotal  string    `json:"valor_total"`
	AtorNome    string    `json:"ator_nome"`
	CriadoEm    time.Time `json:"criado_em"`
	Homologado  bool      `json:"homologado"`
}

type BoletoRemessaDetalhe struct {
	BoletoRemessa
	Itens []BoletoRemessaItem `json:"itens"`
	Aviso string              `json:"aviso" doc:"Lembrete sobre o layout (ex.: ainda sem homologação)"`
}

type PaginaBoletoRemessas struct {
	Items   []BoletoRemessa `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

func agoraBR() time.Time {
	return time.Now().In(br.Local())
}

const remessaCols = `r.id, r.numero, r.arquivo_nome, fp.nome, r.banco, r.formato, r.quantidade, r.valor_total, coalesce(r.ator_nome, ''), r.created_at`

func lerRemessa(r pgx.CollectableRow) (BoletoRemessa, error) {
	var x BoletoRemessa
	var v decimal.Decimal
	err := r.Scan(&x.ID, &x.Numero, &x.ArquivoNome, &x.FormaNome, &x.Banco, &x.Formato, &x.Quantidade, &v, &x.AtorNome, &x.CriadoEm)
	x.ValorTotal, x.BancoNome = num.S2(v), nomeBanco(x.Banco)
	for _, b := range cnab.Catalogo() {
		if b.Codigo == x.Banco {
			x.Homologado = b.Homologado
		}
	}
	return x, err
}

func (s *Service) GerarRemessa(ctx context.Context, in BoletoRemessaInput) (BoletoRemessaDetalhe, error) {
	if err := perms.Require(ctx, "financeiro.boletos.exportar"); err != nil {
		return BoletoRemessaDetalhe{}, err
	}
	var out BoletoRemessaDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := carregarConfigBoleto(ctx, tx, in.FormaPagamentoID)
		if err != nil {
			return err
		}
		if cfg == nil {
			return apperr.Conflict("Esta forma de pagamento não tem a configuração do boleto.")
		}
		if cfg.Formato == formatoAPI {
			return apperr.Conflict("Os boletos desta forma de pagamento são registrados pela API do banco: não há remessa.")
		}
		lay, err := cnab.Obter(cfg.Banco, cfg.Formato)
		if err != nil {
			return apperr.Conflict(err.Error() + ".")
		}
		var mora, multa decimal.Decimal
		var formaNome string
		if err := tx.QueryRow(ctx, `SELECT nome, juros_mora_pct, juros_multa_pct FROM formas_pagamento WHERE id = $1`, in.FormaPagamentoID).Scan(&formaNome, &mora, &multa); err != nil {
			return err
		}
		conta, err := carregarContaBoleto(ctx, tx, cfg.ContaID)
		if err != nil {
			return err
		}

		ids := num.Unicos(in.BoletoIDs)
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() }) // ordem estável dos travamentos (FOR UPDATE)
		rows, err := tx.Query(ctx, `SELECT b.id, b.lancamento_id, l.numero, l.pessoa_id, b.loja_id, b.forma_pagamento_id, b.situacao, b.instrucao, b.escopo, b.nosso_numero, b.nosso_impresso,
				b.sequencial, b.numero_documento, b.emissao, b.vencimento, b.valor, b.banco, b.formato, coalesce(p.razao_social, p.nome, ''), b.carteira, b.convenio, b.conta_bancaria_id
			FROM boletos b JOIN lancamentos l ON l.id = b.lancamento_id LEFT JOIN pessoas p ON p.id = l.pessoa_id
			WHERE b.id = ANY($1) ORDER BY b.sequencial FOR UPDATE OF b`, ids)
		if err != nil {
			return err
		}
		type bol struct {
			id, lancID              uuid.UUID
			numero                  int64
			pessoaID                *uuid.UUID
			lojaID, formaID         uuid.UUID
			situacao                string
			instrucao               *string
			escopo, nosso, impresso string
			seq                     int64
			numDoc                  string
			emissao, venc           time.Time
			valor                   decimal.Decimal
			banco, formato, cliente string
			carteira, convenio      string
			contaID                 uuid.UUID
		}
		bols, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (bol, error) {
			var b bol
			err := r.Scan(&b.id, &b.lancID, &b.numero, &b.pessoaID, &b.lojaID, &b.formaID, &b.situacao, &b.instrucao, &b.escopo, &b.nosso, &b.impresso,
				&b.seq, &b.numDoc, &b.emissao, &b.venc, &b.valor, &b.banco, &b.formato, &b.cliente, &b.carteira, &b.convenio, &b.contaID)
			return b, err
		})
		if err != nil {
			return err
		}
		if len(bols) != len(ids) {
			return apperr.Invalid(map[string]string{"boleto_ids": "Algum boleto selecionado não existe."})
		}
		loja := bols[0].lojaID
		for _, b := range bols {
			if err := perms.RequireLoja(ctx, tx, b.lojaID); err != nil {
				return err
			}
		}
		lojaNome, lojaCNPJ, err := carregarLojaBoleto(ctx, tx, loja)
		if err != nil {
			return err
		}
		ced := cedenteBoleto(*cfg, conta, lojaNome, lojaCNPJ)
		if m := lay.ValidarCedente(ced); len(m) > 0 {
			return apperr.Conflict(primeiroErro(m))
		}
		escopo := ced.Escopo(cfg.Banco)

		var titulos []cnab.Titulo
		var itens []BoletoRemessaItem
		var total decimal.Decimal
		movs := map[uuid.UUID]cnab.Movimento{}
		for _, b := range bols {
			switch {
			case b.lojaID != loja:
				return apperr.Conflict("A remessa é de uma única loja:  há boletos de lojas diferentes.")
			case b.formaID != in.FormaPagamentoID:
				return apperr.Conflict(fmt.Sprintf("O boleto %s é de outra forma de pagamento.", b.impresso))
			case b.escopo != escopo || b.banco != cfg.Banco || b.formato != cfg.Formato || b.carteira != cfg.Carteira || b.convenio != cfg.Convenio || b.contaID != cfg.ContaID:
				return apperr.Conflict(fmt.Sprintf("A configuração do boleto foi alterada depois que o boleto %s foi emitido (banco, layout, carteira, convênio ou conta). Cancele-o e gere outro.", b.impresso))
			}
			mov := cnab.Entrada
			switch {
			case b.instrucao != nil && *b.instrucao == "baixa":
				mov = cnab.Baixa
			case b.instrucao != nil && *b.instrucao == "protesto":
				mov = cnab.Protesto
			case b.situacao != BoletoNaoEnviado:
				return apperr.Conflict(fmt.Sprintf("O boleto %s não tem nada a enviar (situação: %s).", b.impresso, b.situacao))
			}
			nosso, err := lay.NossoNumero(ced, b.seq)
			if err != nil || nosso.Arquivo != b.nosso {
				return apperr.Conflict(fmt.Sprintf("O nosso número do boleto %s não confere com a configuração atual.", b.impresso))
			}
			var pag cnab.Pagador
			if b.pessoaID != nil {
				if pag, err = carregarPagador(ctx, tx, *b.pessoaID); err != nil {
					return err
				}
			}
			// Os campos de documento do CNAB só guardam números: entrada e protesto com CNPJ de letras param aqui.
			// A baixa sai como antes (só os números): o título já está no banco, que o acha pelo nosso número, e não há
			// prova de que todo leiaute aceite o documento zerado (no CNAB 400, «00» nem sempre é um tipo previsto).
			if mov != cnab.Baixa && temLetras(pag.Documento) {
				return apperr.Conflict(fmt.Sprintf("Boleto %s: %s Cancele-o.", b.impresso, msgClienteComLetras))
			}
			titulos = append(titulos, cnab.Titulo{Nosso: nosso, SeuNumero: b.numDoc, Vencimento: b.venc, Emissao: b.emissao, Valor: b.valor, Especie: cfg.Especie, Aceite: cfg.Aceite,
				MoraPct: mora.Round(2), MultaPct: multa.Round(2), Instrucao1: cfg.Instrucao1, Instrucao2: cfg.Instrucao2, DiasProtesto: cfg.DiasProtesto, Pagador: pag, Movimento: mov})
			itens = append(itens, BoletoRemessaItem{BoletoID: b.id, LancamentoNumero: b.numero, NossoNumero: b.impresso, Movimento: string(mov), Cliente: b.cliente,
				Vencimento: b.venc.Format("2006-01-02"), Valor: num.S2(b.valor)})
			movs[b.id] = mov
			if mov == cnab.Entrada {
				total = total.Add(b.valor)
			}
		}

		nsa, err := db.NextCodigo(ctx, tx, "boleto_remessa:"+escopo)
		if err != nil {
			return err
		}
		agora := agoraBR()
		rem := cnab.Remessa{Cedente: ced, Numero: int(nsa), Geracao: agora, Titulos: titulos}
		arq, err := lay.GerarRemessa(rem)
		if err != nil {
			return apperr.Conflict("Não foi possível gerar o arquivo: " + err.Error() + ".")
		}
		nome := lay.NomeArquivo(rem)
		id := uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO boleto_remessas (id, tenant_id, loja_id, forma_pagamento_id, conta_bancaria_id, banco, formato, escopo, numero, arquivo_nome, conteudo, sha256, quantidade, valor_total, ator_nome, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			id, loja, in.FormaPagamentoID, cfg.ContaID, cfg.Banco, cfg.Formato, escopo, nsa, nome, string(arq), token.HashHexDe(arq), len(titulos), total, authctx.Atual(ctx).Nome, criador); err != nil {
			return err
		}
		for i, it := range itens {
			if _, err := tx.Exec(ctx, `INSERT INTO boleto_remessa_itens (tenant_id, remessa_id, ordem, boleto_id, movimento, valor) VALUES (app_tenant(), $1, $2, $3, $4, $5)`,
				id, i+1, it.BoletoID, it.Movimento, decimal.RequireFromString(it.Valor)); err != nil {
				return err
			}
			switch movs[it.BoletoID] {
			case cnab.Entrada:
				if _, err := tx.Exec(ctx, `UPDATE boletos SET situacao = 'enviado', enviado_em = now(), updated_at = now() WHERE id = $1`, it.BoletoID); err != nil {
					return err
				}
			default:
				if _, err := tx.Exec(ctx, `UPDATE boletos SET instrucao = NULL, updated_at = now() WHERE id = $1`, it.BoletoID); err != nil {
					return err
				}
			}
			if err := audit.Log(ctx, tx, "boleto", it.BoletoID, "remessa_"+it.Movimento, map[string]any{"remessa_id": id, "numero": nsa, "arquivo": nome}); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "boleto_remessa", id, "gerada", map[string]any{"numero": nsa, "quantidade": len(titulos), "arquivo": nome}); err != nil {
			return err
		}
		out, err = obterRemessa(ctx, tx, id)
		return err
	})
	return out, err
}

func obterRemessa(ctx context.Context, tx pgx.Tx, id uuid.UUID) (BoletoRemessaDetalhe, error) {
	var out BoletoRemessaDetalhe
	var lojaRem uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM boleto_remessas WHERE id = $1`, id).Scan(&lojaRem); err != nil {
		if err == pgx.ErrNoRows {
			return out, apperr.NotFound("Remessa")
		}
		return out, err
	}
	if err := perms.RequireLoja(ctx, tx, lojaRem); err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT `+remessaCols+` FROM boleto_remessas r JOIN formas_pagamento fp ON fp.id = r.forma_pagamento_id WHERE r.id = $1`, id)
	if err != nil {
		return out, err
	}
	out.BoletoRemessa, err = pgx.CollectExactlyOneRow(rows, lerRemessa)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Remessa")
	}
	if err != nil {
		return out, err
	}
	ir, err := tx.Query(ctx, `SELECT i.boleto_id, l.numero, b.nosso_impresso, i.movimento, coalesce(p.razao_social, p.nome, ''), b.vencimento, i.valor
		FROM boleto_remessa_itens i JOIN boletos b ON b.id = i.boleto_id JOIN lancamentos l ON l.id = b.lancamento_id LEFT JOIN pessoas p ON p.id = l.pessoa_id
		WHERE i.remessa_id = $1 ORDER BY i.ordem`, id)
	if err != nil {
		return out, err
	}
	out.Itens, err = pgx.CollectRows(ir, func(r pgx.CollectableRow) (BoletoRemessaItem, error) {
		var it BoletoRemessaItem
		var venc time.Time
		var v decimal.Decimal
		err := r.Scan(&it.BoletoID, &it.LancamentoNumero, &it.NossoNumero, &it.Movimento, &it.Cliente, &venc, &v)
		it.Vencimento, it.Valor = venc.Format("2006-01-02"), num.S2(v)
		return it, err
	})
	if err != nil {
		return out, err
	}
	for _, b := range cnab.Catalogo() {
		if b.Codigo == out.Banco && !b.Homologado {
			out.Aviso = "Layout ainda sem homologação com arquivo real: importe a remessa no internet banking e confira o resultado antes de enviar todos os boletos."
		}
	}
	return out, nil
}

func (s *Service) ObterRemessa(ctx context.Context, id uuid.UUID) (BoletoRemessaDetalhe, error) {
	if err := perms.Require(ctx, "financeiro.boletos.exportar|financeiro.boletos.ver"); err != nil {
		return BoletoRemessaDetalhe{}, err
	}
	var out BoletoRemessaDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterRemessa(ctx, tx, id)
		return err
	})
	return out, err
}

// ArquivoRemessa devolve o arquivo guardado (para baixar de novo) e o nome sugerido.
func (s *Service) ArquivoRemessa(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, "financeiro.boletos.exportar"); err != nil {
		return nil, "", err
	}
	var conteudo, nome string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT conteudo, arquivo_nome, loja_id FROM boleto_remessas WHERE id = $1`, id).Scan(&conteudo, &nome, &loja); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "boleto_remessa", id, "baixada", nil)
	})
	if err == pgx.ErrNoRows {
		return nil, "", apperr.NotFound("Remessa")
	}
	return []byte(conteudo), nome, err
}

func (s *Service) ListarRemessas(ctx context.Context, page, per int, lojaID string) (PaginaBoletoRemessas, error) {
	if err := perms.Require(ctx, "financeiro.boletos.exportar|financeiro.boletos.ver"); err != nil {
		return PaginaBoletoRemessas{}, err
	}
	j := s.db.Janela(ctx, page, per, 200)
	page, per = j.Page, j.Per
	out := PaginaBoletoRemessas{Items: []BoletoRemessa{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		all := !filtrar
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boleto_remessas WHERE $1 OR loja_id = ANY($2)`, all, lojas).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+remessaCols+` FROM boleto_remessas r JOIN formas_pagamento fp ON fp.id = r.forma_pagamento_id
			WHERE $1 OR r.loja_id = ANY($2) ORDER BY r.created_at DESC`+j.SQL(), all, lojas)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerRemessa)
		return err
	})
	if out.Items == nil {
		out.Items = []BoletoRemessa{}
	}
	return out, err
}
