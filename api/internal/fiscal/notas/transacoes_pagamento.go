package notas

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Transações de pagamento (X-36, NT 2026.006: grupo YC) ----------
//
// Cada transação iniciada antes da nota (Pix dinâmico, boleto, TED...) guarda o identificador no prestador, o meio (tabela do IT 2026.001),
// o CNPJ do recebedor e a base do CNPJ do PSP. O pagamento da nota aponta para ela por `transacao_id` e, com a chave
// `vincular_pagamento` ligada na loja, o XML leva o grupo gPgtoVinc. Sem a chave, ou sem transação, a nota sai sem vínculo (permitido).

// basePSPPorBanco traz a base do CNPJ da instituição das conexões bancárias por API (código COMPE). Só o Banco Inter está integrado.
var basePSPPorBanco = map[string]string{"077": "00416968"}

type TransacaoPagamentoInput struct {
	LojaID        *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Loja da transação; vazio = loja atual"`
	BancoAPIPixID *uuid.UUID `json:"banco_api_pix_id,omitempty" required:"false" doc:"Cobrança Pix dinâmica emitida pela API do banco: preenche o identificador (txid), o meio 17, o valor e a base do CNPJ do banco"`
	IDTransacao   string     `json:"id_transacao,omitempty" required:"false" maxLength:"35" doc:"Identificador da transação no prestador de pagamento (txid do Pix, nosso número do boleto...), de 2 a 35 caracteres"`
	Meio          string     `json:"meio,omitempty" required:"false" enum:"15,17,18,20,23,24" doc:"Meio de pagamento do IT 2026.001: 15 boleto, 17 Pix QRCode, 18 TED, 20 Pix chave ou QRCode estático, 23 Pix automático, 24 TEF/booktransfer. Cartão não entra no vínculo"`
	CNPJReceb     string     `json:"cnpj_receb,omitempty" required:"false" doc:"CNPJ completo de quem recebe do adquirente (aceita máscara e CNPJ alfanumérico); vazio = CNPJ da loja"`
	CNPJBasePSP   string     `json:"cnpj_base_psp,omitempty" required:"false" doc:"Base do CNPJ (8 caracteres) da instituição financeira ou de pagamento do recebedor"`
	Valor         string     `json:"valor,omitempty" required:"false" doc:"Valor da transação (informativo, para conferência)" jsonschema:"Valor da transação em reais, informativo, para conferência (vírgula também vale; no máximo 2 casas)"`
	Origem        string     `json:"origem,omitempty" required:"false" enum:"manual,boleto,link_pagamento" doc:"De onde veio a transação; Pix do banco usa banco_api_pix_id" jsonschema:"De onde veio a transação. Valores: manual, boleto, link_pagamento. Pix do banco usa banco_api_pix_id"`
	Observacao    string     `json:"observacao,omitempty" required:"false" maxLength:"200" jsonschema:"observação, opcional"`
}

type TransacaoPagamento struct {
	ID            uuid.UUID  `json:"id"`
	LojaID        uuid.UUID  `json:"loja_id"`
	IDTransacao   string     `json:"id_transacao"`
	Meio          string     `json:"meio"`
	MeioNome      string     `json:"meio_nome"`
	CNPJReceb     string     `json:"cnpj_receb"`
	CNPJBasePSP   string     `json:"cnpj_base_psp"`
	Valor         string     `json:"valor,omitempty"`
	Origem        string     `json:"origem"`
	BancoAPIPixID *uuid.UUID `json:"banco_api_pix_id,omitempty"`
	Observacao    string     `json:"observacao"`
	EmNotas       int        `json:"em_notas" doc:"Notas fiscais que apontam para esta transação"`
	CriadoEm      time.Time  `json:"criado_em"`
}

// notaSeguraTransacao é o filtro das notas que seguram a transação (não se reutiliza nem se exclui): as autorizadas e as que estão
// sendo transmitidas ou com resposta incerta (processando, ainda como rascunho no banco). Rejeitadas, denegadas, canceladas,
// inutilizadas e rascunhos parados liberam a transação.
func notaSeguraTransacao(a string) string {
	return `(` + a + `status = 'autorizada' OR (` + a + `status = 'rascunho' AND (` + a + `transmitindo_desde IS NOT NULL OR ` + a + `emissao_incerta)))`
}

// transacaoEmNotas conta as notas que seguram a transação `t` (coluna em_notas e filtro de situação da lista).
var transacaoEmNotas = `(SELECT count(*) FROM notas_fiscais n WHERE n.deleted_at IS NULL AND ` + notaSeguraTransacao("n.") + ` AND n.pagamentos @> jsonb_build_array(jsonb_build_object('transacao_id', t.id::text)))`

var transacaoCols = `t.id, t.loja_id, t.id_transacao, t.tp_meio_pgto, t.cnpj_receb, t.cnpj_base_psp, coalesce(t.valor::text,''), t.origem, t.banco_api_pix_id, t.observacao,
	` + transacaoEmNotas + `::int, t.created_at`

func lerTransacao(r pgx.Row) (TransacaoPagamento, error) {
	var t TransacaoPagamento
	err := r.Scan(&t.ID, &t.LojaID, &t.IDTransacao, &t.Meio, &t.CNPJReceb, &t.CNPJBasePSP, &t.Valor, &t.Origem, &t.BancoAPIPixID, &t.Observacao, &t.EmNotas, &t.CriadoEm)
	t.MeioNome = fiscal.MeiosVinculoPagamento[t.Meio]
	return t, err
}

// FiltroTransacoesPagamento é a lista de sempre (busca, página) mais a situação e o dia da criação, que a tela
// filtrava no navegador e, com a lista paginada (ROB-30), deixariam de fora as linhas das páginas não carregadas.
type FiltroTransacoesPagamento struct {
	httpapi.ListParams
	Situacao string `query:"situacao" enum:"livre,vinculada," doc:"livre = em nenhuma nota; vinculada = numa nota que a segura; vazio = todas"`
	De       string `query:"de" doc:"Criadas a partir do dia (AAAA-MM-DD, horário de Brasília)"`
	Ate      string `query:"ate" doc:"Criadas até o dia (AAAA-MM-DD, horário de Brasília)"`
}

func (s *Service) ListarTransacoesPagamento(ctx context.Context, fl FiltroTransacoesPagamento) (httpapi.Page[TransacaoPagamento], error) {
	out := httpapi.Page[TransacaoPagamento]{Items: []TransacaoPagamento{}}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	lp := fl.ListParams
	f := apperr.Fields{}
	br.PeriodoAceito(f, fl.De, fl.Ate) // só confere: com data inválida, volta antes de consultar
	if fl.Situacao != "" && fl.Situacao != "livre" && fl.Situacao != "vinculada" {
		f.Add("situacao", "Use «livre» ou «vinculada».") // o MCP não passa pelo enum do HTTP
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	j := s.paginar(ctx, lp)
	out.Page, out.PerPage = j.Page, j.Per
	ord := "t.created_at DESC"
	if lp.Order == "asc" {
		ord = "t.created_at"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes().ComArgs(authctx.Atual(ctx).LojaID, db.Contem(strings.TrimSpace(lp.Q)))
		filtro := ` WHERE t.loja_id = $1 AND (t.id_transacao ILIKE $2 OR t.cnpj_receb ILIKE $2)`
		switch fl.Situacao {
		case "livre":
			filtro += ` AND ` + transacaoEmNotas + ` = 0`
		case "vinculada":
			filtro += ` AND ` + transacaoEmNotas + ` > 0`
		}
		dia := `(t.created_at AT TIME ZONE 'America/Sao_Paulo')::date`
		if fl.De != "" {
			filtro += fmt.Sprintf(` AND %s >= %s::date`, dia, c.Param(fl.De))
		}
		if fl.Ate != "" {
			filtro += fmt.Sprintf(` AND %s <= %s::date`, dia, c.Param(fl.Ate))
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_transacoes_pagamento t`+filtro, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		// x:ok sql: filtro só com $n; a janela vem de db.Janela (inteiros)
		rows, err := tx.Query(ctx, `SELECT `+transacaoCols+` FROM fiscal_transacoes_pagamento t`+filtro+` ORDER BY `+ord+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := lerTransacao(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, t)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) CriarTransacaoPagamento(ctx context.Context, in TransacaoPagamentoInput) (TransacaoPagamento, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.criar"); err != nil {
		return TransacaoPagamento{}, err
	}
	f := apperr.Fields{}
	in.IDTransacao = strings.TrimSpace(in.IDTransacao)
	in.CNPJReceb = br.DocCNPJ(in.CNPJReceb)
	in.CNPJBasePSP = strings.ToUpper(strings.TrimSpace(in.CNPJBasePSP))
	in.Origem = strings.TrimSpace(in.Origem)
	var out TransacaoPagamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja := s.lojaAlvo(ctx, num.Val(in.LojaID))
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		var cnpjLoja string
		if err := tx.QueryRow(ctx, `SELECT coalesce(cnpj,'') FROM lojas WHERE id = $1`, loja).Scan(&cnpjLoja); err != nil {
			return apperr.NotFound("Loja")
		}
		valor := strings.TrimSpace(in.Valor)
		origem := in.Origem
		if origem == "" {
			origem = "manual"
		}
		if in.BancoAPIPixID != nil {
			var txid, banco string
			var v decimal.Decimal
			err := tx.QueryRow(ctx, `SELECT p.txid, p.valor, c.banco FROM banco_api_pix p JOIN banco_api_conexoes c ON c.id = p.conexao_id WHERE p.id = $1 AND p.loja_id = $2`, *in.BancoAPIPixID, loja).Scan(&txid, &v, &banco)
			if err == pgx.ErrNoRows {
				f.Add("banco_api_pix_id", "Cobrança Pix não encontrada nesta loja.")
			} else if err != nil {
				return err
			} else {
				origem = "banco_api_pix"
				if in.IDTransacao == "" {
					in.IDTransacao = txid
				}
				if in.Meio == "" {
					in.Meio = "17"
				}
				if in.CNPJBasePSP == "" {
					in.CNPJBasePSP = basePSPPorBanco[banco]
				}
				if valor == "" {
					valor = v.StringFixed(2)
				}
			}
		}
		if in.CNPJReceb == "" {
			in.CNPJReceb = br.DocCNPJ(cnpjLoja)
		}
		// As mesmas regras do grupo YC que a SEFAZ aplica (1273, 1274), para barrar a transação já no cadastro.
		for _, e := range fiscal.ValidarVinculosPagamento([]fiscal.PagamentoVinculado{{NPag: 1, IDTransacao: in.IDTransacao, Meio: in.Meio, CNPJReceb: in.CNPJReceb, CNPJBasePSP: in.CNPJBasePSP}}) {
			f.Add(campoDoErroYC(e), e)
		}
		vd := valorTransacao(f, valor)
		if err := f.Err(); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO fiscal_transacoes_pagamento (id, tenant_id, loja_id, id_transacao, tp_meio_pgto, cnpj_receb, cnpj_base_psp, valor, origem, banco_api_pix_id, observacao, created_by)
			VALUES ($1, app_tenant(), $2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			id, loja, in.IDTransacao, in.Meio, in.CNPJReceb, in.CNPJBasePSP, vd, origem, in.BancoAPIPixID, strings.TrimSpace(in.Observacao), authctx.Atual(ctx).AtorID()); err != nil {
			return db.ConflitoEmCampo(err, "id_transacao", "Já existe uma transação com este identificador nesta loja.")
		}
		if err := audit.Log(ctx, tx, "fiscal_transacao_pagamento", id, "criada", map[string]any{"id_transacao": in.IDTransacao, "meio": in.Meio, "origem": origem}); err != nil {
			return err
		}
		var err error
		out, err = lerTransacao(tx.QueryRow(ctx, `SELECT `+transacaoCols+` FROM fiscal_transacoes_pagamento t WHERE t.id = $1`, id))
		return err
	})
	return out, err
}

func campoDoErroYC(e string) string {
	switch {
	case strings.Contains(e, "1273"):
		return "meio"
	case strings.Contains(e, "1274"):
		return "cnpj_receb"
	case strings.Contains(e, "YC07"):
		return "cnpj_base_psp"
	}
	return "id_transacao"
}

func (s *Service) ExcluirTransacaoPagamento(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "fiscal.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		t, err := lerTransacao(tx.QueryRow(ctx, `SELECT `+transacaoCols+` FROM fiscal_transacoes_pagamento t WHERE t.id = $1`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Transação de pagamento")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, t.LojaID); err != nil {
			return err
		}
		if t.EmNotas > 0 {
			return apperr.Conflict("Esta transação está em " + texto.Plural(t.EmNotas, "nota fiscal", "notas fiscais") + " e não pode ser excluída.")
		}
		// X-37: o evento 110300 já enviado aponta para a transação (fica no histórico fiscal da nota).
		var eventos int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM nota_eventos WHERE transacao_id = $1`, id).Scan(&eventos); err != nil {
			return err
		}
		if eventos > 0 {
			return apperr.Conflict("Esta transação tem " + texto.Plural(eventos, "evento de vínculo enviado", "eventos de vínculo enviados") + " à SEFAZ e não pode ser excluída.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fiscal_transacoes_pagamento WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fiscal_transacao_pagamento", id, "excluida", map[string]any{"id_transacao": t.IDTransacao})
	})
}

// conferirTransacoesDaNota confere, ao gravar a nota, que cada `transacao_id` dos pagamentos é da loja e não se repete na nota.
func conferirTransacoesDaNota(ctx context.Context, tx pgx.Tx, f apperr.Fields, loja uuid.UUID, pags []NotaPagamento) error {
	vistas := map[uuid.UUID]bool{}
	for i, p := range pags {
		if p.TransacaoID == nil {
			continue
		}
		campo := fmt.Sprintf("pagamentos[%d].transacao_id", i)
		if vistas[*p.TransacaoID] {
			f.Add(campo, "A mesma transação não pode vincular dois pagamentos da nota.")
			continue
		}
		vistas[*p.TransacaoID] = true
		var meio string
		err := tx.QueryRow(ctx, `SELECT tp_meio_pgto FROM fiscal_transacoes_pagamento WHERE id = $1 AND loja_id = $2`, *p.TransacaoID, loja).Scan(&meio)
		if err == pgx.ErrNoRows {
			f.Add(campo, "Transação de pagamento não encontrada nesta loja.")
		} else if err != nil {
			return err
		}
	}
	return nil
}

// preencherVinculosPagamento monta o grupo YC (X-36) a partir das transações apontadas pelos pagamentos. Só age com a chave da loja
// ligada; sem ela, ou sem transação, a nota sai sem vínculo (a NT 2026.006 admite). O nPag é a posição do pagamento entre os vinculados.
func (s *Service) preencherVinculosPagamento(ctx context.Context, n *fiscal.Nota, nota NotaFiscal, cfg FiscalConfig, f *problemas) {
	if cfg.VincularPagamento == nil || !*cfg.VincularPagamento {
		return
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for i, p := range nota.Pagamentos {
			if p.TransacaoID == nil {
				continue
			}
			campo := fmt.Sprintf("pagamentos[%d].transacao_id", i)
			var v fiscal.PagamentoVinculado
			// Trava a linha da transação: duas emissões simultâneas com a mesma transação se enfileiram aqui, e a segunda enxerga a primeira.
			err := tx.QueryRow(ctx, `SELECT id_transacao, tp_meio_pgto, cnpj_receb, cnpj_base_psp FROM fiscal_transacoes_pagamento WHERE id = $1 AND loja_id = $2 FOR UPDATE`, *p.TransacaoID, nota.LojaID).
				Scan(&v.IDTransacao, &v.Meio, &v.CNPJReceb, &v.CNPJBasePSP)
			if err == pgx.ErrNoRows {
				f.addCampo(campo, "A transação de pagamento vinculada não existe mais nesta loja.")
				continue
			}
			if err != nil {
				return err
			}
			var outra int64
			if err := tx.QueryRow(ctx, `SELECT coalesce(min(numero),0) FROM notas_fiscais WHERE id <> $1 AND deleted_at IS NULL AND `+notaSeguraTransacao("")+` AND pagamentos @> jsonb_build_array(jsonb_build_object('transacao_id', $2::text))`,
				nota.ID, p.TransacaoID.String()).Scan(&outra); err != nil {
				return err
			}
			if outra == 0 {
				// X-37: vínculo vigente (110300 registrado ou pendente, sem cancelamento registrado) em outra nota autorizada.
				if err := tx.QueryRow(ctx, `SELECT coalesce(min(n.numero),0) FROM nota_eventos e JOIN notas_fiscais n ON n.id = e.nota_id
					WHERE e.tipo = 'vinculo_pagamento' AND e.transacao_id = $1 AND e.nota_id <> $2 AND e.status IN ('registrado','pendente') AND n.deleted_at IS NULL
					AND NOT EXISTS (SELECT 1 FROM nota_eventos c WHERE c.alvo_id = e.id AND c.tipo = 'cancelamento_vinculo' AND c.status = 'registrado')`, *p.TransacaoID, nota.ID).Scan(&outra); err != nil {
					return err
				}
			}
			if outra > 0 {
				f.addCampo(campo, fmt.Sprintf("A transação %s já está vinculada à nota nº %d.", v.IDTransacao, outra))
				continue
			}
			v.NPag = len(n.VinculosPagamento) + 1
			n.VinculosPagamento = append(n.VinculosPagamento, v)
		}
		return nil
	})
	if err != nil {
		f.add("Não foi possível ler as transações de pagamento: " + err.Error())
	}
}

// ---------- Seletor «Pix do Inter» (X-36c) ----------

// bancoInter é o código COMPE do Banco Inter, o único integrado por API (basePSPPorBanco).
const bancoInter = "077"

// PixInterPago é uma cobrança Pix do Inter já paga e ainda sem transação cadastrada: escolhida, vira a transação (txid, meio 17,
// valor e base do PSP preenchidos por CriarTransacaoPagamento).
type PixInterPago struct {
	ID          uuid.UUID `json:"id" doc:"Use como banco_api_pix_id ao cadastrar a transação"`
	IDTransacao string    `json:"id_transacao" doc:"txid da cobrança"`
	Valor       string    `json:"valor"`
	ValorPago   string    `json:"valor_pago,omitempty"`
	PagoEm      string    `json:"pago_em,omitempty" doc:"AAAA-MM-DD"`
	EndToEnd    string    `json:"end_to_end,omitempty"`
	CNPJBasePSP string    `json:"cnpj_base_psp"`
}

// lojaDaEmpresa é o perms.LojaAlvo que também confere que a loja informada é da empresa (regra 2): quem tem todas as lojas passava
// com a de outra empresa e recebia uma resposta vazia, como se ela existisse.
func lojaDaEmpresa(ctx context.Context, tx pgx.Tx, informada uuid.UUID) (uuid.UUID, error) {
	loja, err := perms.LojaAlvo(ctx, tx, informada)
	if err != nil || informada == uuid.Nil {
		return loja, err
	}
	f := apperr.Fields{}
	if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "Loja não encontrada.", loja); err != nil {
		return loja, err
	}
	return loja, f.Err()
}

// PixInterPagos é a resposta do seletor: sem a conta do Inter configurada (conexão ativa com Pix), contaConfigurada é falso e a tela
// esconde o seletor.
type PixInterPagos struct {
	ContaConfigurada bool           `json:"conta_configurada"`
	Items            []PixInterPago `json:"items"`
}

// ListarPixInterPagos lista as cobranças Pix pagas do Inter na loja que ainda não viraram transação. Lê só o que o Nitrous já guarda
// (banco_api_pix, atualizado pelos avisos e pela conciliação do banco); não chama o banco.
func (s *Service) ListarPixInterPagos(ctx context.Context, lojaID uuid.UUID) (PixInterPagos, error) {
	out := PixInterPagos{Items: []PixInterPago{}}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDaEmpresa(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM banco_api_conexoes WHERE banco = $1 AND ativo AND usa_pix)`, bancoInter).Scan(&out.ContaConfigurada); err != nil || !out.ContaConfigurada {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT p.id, p.txid, p.valor, p.valor_pago, p.pago_em, p.end_to_end
			FROM banco_api_pix p JOIN banco_api_conexoes c ON c.id = p.conexao_id
			WHERE p.loja_id = $1 AND c.banco = $2 AND p.situacao = 'paga'
			  AND NOT EXISTS (SELECT 1 FROM fiscal_transacoes_pagamento t WHERE t.banco_api_pix_id = p.id)
			ORDER BY p.pago_em DESC NULLS LAST, p.created_at DESC LIMIT 100`, loja, bancoInter)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x PixInterPago
			var v decimal.Decimal
			var vp *decimal.Decimal
			var pago *time.Time
			if err := rows.Scan(&x.ID, &x.IDTransacao, &v, &vp, &pago, &x.EndToEnd); err != nil {
				return err
			}
			x.Valor = v.StringFixed(2)
			if vp != nil {
				x.ValorPago = vp.StringFixed(2)
			}
			if pago != nil {
				x.PagoEm = pago.Format("2006-01-02")
			}
			x.CNPJBasePSP = basePSPPorBanco[bancoInter]
			out.Items = append(out.Items, x)
		}
		return rows.Err()
	})
	return out, err
}

// valorTransacao lê o valor digitado da transação por num.Texto («1.234,56» ou «1234.56»; DUP-121). Vazio vira nil (sem
// valor); fora do formato, zero ou negativo registra o erro do campo.
func valorTransacao(f apperr.Fields, valor string) *decimal.Decimal {
	if valor == "" {
		return nil
	}
	d, ok := num.Texto(valor)
	if !ok || !d.IsPositive() {
		f.Add("valor", num.MsgValorPositivo)
		return nil
	}
	return &d
}
