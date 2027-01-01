package financeiro

import (
	"context"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type ContaFixa struct {
	ID                 uuid.UUID          `json:"id"`
	Descricao          string             `json:"descricao"`
	Competencia        string             `json:"competencia" doc:"AAAA-MM-DD. Com competencia_fixa, é a competência da próxima fatura; sem ela, é apenas a data salva no cadastro"`
	CompetenciaFixa    bool               `json:"competencia_fixa" doc:"Verdadeiro = as faturas usam «competencia» e avançam com a recorrência; falso = cada uma usa o próprio vencimento"`
	Valor              string             `json:"valor" doc:"Valor base de cada fatura"`
	Desconto           string             `json:"desconto"`
	Juros              string             `json:"juros"`
	PessoaID           *uuid.UUID         `json:"pessoa_id"`
	FuncionarioID      *uuid.UUID         `json:"funcionario_id"`
	EntidadeNome       string             `json:"entidade_nome"`
	PlanoContaID       uuid.UUID          `json:"plano_conta_id"`
	PlanoContaCodigo   string             `json:"plano_conta_codigo"`
	PlanoContaNome     string             `json:"plano_conta_nome"`
	CentroCustoID      *uuid.UUID         `json:"centro_custo_id"`
	FormaPagamentoID   uuid.UUID          `json:"forma_pagamento_id"`
	FormaNome          string             `json:"forma_nome"`
	ContaBancariaID    uuid.UUID          `json:"conta_bancaria_id"`
	ContaBancariaNome  string             `json:"conta_bancaria_nome"`
	Intervalo          int                `json:"intervalo" doc:"A cada N unidades"`
	Unidade            string             `json:"unidade" enum:"dia,semana,mes,ano"`
	PrimeiroVencimento string             `json:"primeiro_vencimento"`
	ProximoVencimento  string             `json:"proximo_vencimento"`
	GerarDiasAntes     int                `json:"gerar_dias_antes" doc:"A fatura é incluída em Contas a pagar este número de dias antes do vencimento"`
	Repeticao          string             `json:"repeticao" enum:"sempre,vezes,ate"`
	RepeticaoVezes     *int               `json:"repeticao_vezes"`
	RepeticaoAte       string             `json:"repeticao_ate"`
	Gerados            int                `json:"gerados" doc:"Faturas já geradas"`
	Situacao           string             `json:"situacao" enum:"ativa,pausada,encerrada"`
	Observacao         string             `json:"observacao"`
	LojaNome           string             `json:"loja_nome"`
	AtualizadoEm       time.Time          `json:"atualizado_em"`
	Rateio             []LancamentoRateio `json:"rateio" doc:"Rateio do modelo entre planos de contas e centros de custo; cada fatura gerada recebe uma cópia. Vazio: sem rateio. O valor de cada linha é sobre o valor base de cada fatura"`
}

type ContaFixaInput struct {
	edicao.Precondicao
	Descricao   string `json:"descricao" minLength:"1" maxLength:"200" jsonschema:"descrição da conta fixa (até 200 caracteres)"`
	Competencia string `json:"competencia,omitempty" required:"false" doc:"Data de competência da próxima fatura (AAAA-MM-DD); as seguintes avançam com a recorrência. Vazio: cada fatura tem a competência do próprio vencimento" jsonschema:"data de competência da próxima fatura (AAAA-MM-DD); as seguintes avançam junto com a recorrência. Vazio: cada fatura usa o próprio vencimento"`
	Valor       string `json:"valor" jsonschema:"valor de cada fatura em reais, texto decimal, ex.: 350.00 (vírgula também é aceita; no máximo 2 casas)"`
	Desconto    string `json:"desconto,omitempty" required:"false" jsonschema:"desconto em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Juros       string `json:"juros,omitempty" required:"false" jsonschema:"juros em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	// CompetenciaFixa distingue a data escolhida da que voltou na leitura: quem lê e devolve a conta inteira não muda nada.
	CompetenciaFixa *bool      `json:"competencia_fixa,omitempty" required:"false" doc:"Falso = ignora «competencia» (cada fatura usa o próprio vencimento). Sem o campo, vale a data informada, menos quando é a mesma já gravada numa conta sem competência fixa" jsonschema:"falso = cada fatura usa o próprio vencimento; verdadeiro = as faturas usam a data de «competencia»"`
	PessoaID        *uuid.UUID `json:"pessoa_id,omitempty" required:"false" jsonschema:"id (uuid) do fornecedor ou cliente (vazio: nenhum)"`
	FuncionarioID   *uuid.UUID `json:"funcionario_id,omitempty" required:"false" jsonschema:"id (uuid) do funcionário (vazio: nenhum)"`
	PlanoContaID    uuid.UUID  `json:"plano_conta_id,omitempty" required:"false" doc:"Obrigatório, a menos que haja rateio" jsonschema:"id (uuid) do plano de contas (conta do último nível); obrigatório, a menos que haja rateio"`
	CentroCustoID   *uuid.UUID `json:"centro_custo_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo (vazio: nenhum)"`
	// Rateio do modelo: as faturas geradas daqui em diante recebem uma cópia; as já geradas não mudam.
	Rateio            []LancamentoRateioInput `json:"rateio,omitempty" maxItems:"200" required:"false" doc:"Divide o valor de cada fatura entre planos de contas e centros de custo; a soma deve ser 100%. A primeira linha passa a ser a classificação principal. Mudar o rateio não altera faturas já geradas" jsonschema:"divide o valor entre planos de contas e centros de custo (a soma deve ser 100%); vazio: sem rateio"`
	FormaPagamentoID  uuid.UUID               `json:"forma_pagamento_id" jsonschema:"id (uuid) da forma de pagamento"`
	ContaBancariaID   uuid.UUID               `json:"conta_bancaria_id" jsonschema:"id (uuid) da conta bancária"`
	Intervalo         int                     `json:"intervalo,omitempty" required:"false" minimum:"0" maximum:"365" doc:"A cada N unidades. Vazio: 1"`
	Unidade           string                  `json:"unidade,omitempty" required:"false" enum:"dia,semana,mes,ano," doc:"Valores: dia, semana, mes, ano. Vazio: mes"`
	ProximoVencimento string                  `json:"proximo_vencimento" doc:"Vencimento da primeira fatura (AAAA-MM-DD)"`
	GerarDiasAntes    *int                    `json:"gerar_dias_antes,omitempty" required:"false" minimum:"0" maximum:"90" doc:"Vazio: 5"`
	Repeticao         string                  `json:"repeticao,omitempty" required:"false" enum:"sempre,vezes,ate," doc:"Valores: sempre, vezes (use repeticao_vezes), ate (use repeticao_ate). Vazio: sempre"`
	RepeticaoVezes    int                     `json:"repeticao_vezes,omitempty" required:"false" minimum:"0" maximum:"1000" jsonschema:"quantidade de faturas, quando repeticao = vezes"`
	RepeticaoAte      string                  `json:"repeticao_ate,omitempty" required:"false" jsonschema:"data final das faturas (AAAA-MM-DD), quando repeticao = ate"`
	GerarAgora        *bool                   `json:"gerar_agora,omitempty" required:"false" doc:"Gera a primeira fatura já ao salvar (padrão: sim)"`
	Observacao        string                  `json:"observacao,omitempty" required:"false" maxLength:"2000" jsonschema:"observação livre (até 2000 caracteres)"`
}

type FiltroFixas struct {
	Q        string `query:"q" doc:"Descrição"`
	Situacao string `query:"situacao" enum:"ativa,pausada,encerrada,"`
	LojaID   string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Page     int    `query:"page" default:"1" minimum:"1"`
	PerPage  int    `query:"per_page" minimum:"1" maximum:"500"`
}

type PaginaFixas struct {
	Items   []ContaFixa `json:"items"`
	Total   int         `json:"total"`
	Page    int         `json:"page"`
	PerPage int         `json:"per_page"`
}

type GeracaoFixas struct {
	Gerados int `json:"gerados" doc:"Faturas criadas em Contas a pagar"`
}

const fixaSelect = `SELECT f.id, f.descricao, f.competencia, f.valor, f.desconto, f.juros, f.pessoa_id, f.funcionario_id, coalesce(p.razao_social, p.nome, fu.nome, ''),
	f.plano_conta_id, pc.codigo, pc.nome, f.centro_custo_id, f.forma_pagamento_id, fp.nome, f.conta_bancaria_id, cb.nome, f.intervalo, f.unidade,
	f.primeiro_vencimento, f.proximo_vencimento, f.gerar_dias_antes, f.repeticao, f.repeticao_vezes, f.repeticao_ate, f.gerados, f.situacao, coalesce(f.observacao,''), lj.nome,
	f.loja_id, f.updated_at, f.competencia_indice
	FROM contas_fixas f JOIN lojas lj ON lj.id = f.loja_id JOIN plano_contas pc ON pc.id = f.plano_conta_id JOIN formas_pagamento fp ON fp.id = f.forma_pagamento_id
	JOIN contas_bancarias cb ON cb.id = f.conta_bancaria_id LEFT JOIN pessoas p ON p.id = f.pessoa_id LEFT JOIN funcionarios fu ON fu.id = f.funcionario_id`

type fixaRow struct {
	ContaFixa
	loja                           uuid.UUID
	competencia, primeiro, proximo time.Time
	ate                            *time.Time
	valor, desconto, juros         decimal.Decimal
	competenciaIndice              *int // nil = a competência de cada fatura é o vencimento dela
	rateio                         []linhaRateio
}

// competenciaDaProxima é a competência da próxima fatura a gerar (número Gerados, contado de zero).
func (cf fixaRow) competenciaDaProxima() time.Time {
	if cf.competenciaIndice == nil {
		return cf.proximo
	}
	return somar(cf.competencia, cf.Gerados-*cf.competenciaIndice, cf.Intervalo, cf.Unidade)
}

func lerFixa(r pgx.CollectableRow) (fixaRow, error) {
	var x fixaRow
	err := r.Scan(&x.ID, &x.Descricao, &x.competencia, &x.valor, &x.desconto, &x.juros, &x.PessoaID, &x.FuncionarioID, &x.EntidadeNome,
		&x.PlanoContaID, &x.PlanoContaCodigo, &x.PlanoContaNome, &x.CentroCustoID, &x.FormaPagamentoID, &x.FormaNome, &x.ContaBancariaID, &x.ContaBancariaNome,
		&x.Intervalo, &x.Unidade, &x.primeiro, &x.proximo, &x.GerarDiasAntes, &x.Repeticao, &x.RepeticaoVezes, &x.ate, &x.Gerados, &x.Situacao, &x.Observacao, &x.LojaNome, &x.loja, &x.AtualizadoEm, &x.competenciaIndice)
	x.Valor, x.Desconto, x.Juros = num.S2(x.valor), num.S2(x.desconto), num.S2(x.juros)
	x.CompetenciaFixa = x.competenciaIndice != nil
	x.Competencia = x.competencia.Format("2006-01-02")
	if x.CompetenciaFixa {
		x.Competencia = x.competenciaDaProxima().Format("2006-01-02")
	}
	x.Rateio = []LancamentoRateio{}
	x.PrimeiroVencimento, x.ProximoVencimento, x.RepeticaoAte = x.primeiro.Format("2006-01-02"), x.proximo.Format("2006-01-02"), num.DStr(x.ate)
	return x, err
}

func carregarFixa(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (fixaRow, error) {
	q := fixaSelect + ` WHERE f.id = $1 AND f.deleted_at IS NULL`
	if travar {
		q += ` FOR UPDATE OF f`
	}
	rows, err := tx.Query(ctx, q, id)
	if err != nil {
		return fixaRow{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerFixa)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Conta fixa")
	}
	if err != nil {
		return x, err
	}
	if err := perms.RequireLoja(ctx, tx, x.loja); err != nil {
		return x, err
	}
	um := []fixaRow{x}
	err = preencherRateios(ctx, tx, um)
	return um[0], err
}

// preencherRateios lê de uma vez o rateio das contas fixas dadas, com o valor de cada linha sobre o valor base.
func preencherRateios(ctx context.Context, tx pgx.Tx, contas []fixaRow) error {
	if len(contas) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(contas))
	pos := make(map[uuid.UUID]int, len(contas))
	for i, c := range contas {
		ids[i], pos[c.ID] = c.ID, i
	}
	rows, err := tx.Query(ctx, `SELECT r.conta_fixa_id, r.plano_conta_id, p.codigo, p.nome, r.centro_custo_id, coalesce(c.nome,''), r.percentual
		FROM conta_fixa_rateios r JOIN plano_contas p ON p.id = r.plano_conta_id LEFT JOIN centros_custo c ON c.id = r.centro_custo_id
		WHERE r.conta_fixa_id = ANY($1) ORDER BY r.conta_fixa_id, r.ordem`, ids)
	if err != nil {
		return err
	}
	var fixa uuid.UUID
	var l LancamentoRateio
	var pct decimal.Decimal
	if _, err := pgx.ForEachRow(rows, []any{&fixa, &l.PlanoContaID, &l.PlanoContaCodigo, &l.PlanoContaNome, &l.CentroCustoID, &l.CentroCustoNome, &pct}, func() error {
		i := pos[fixa]
		l.Percentual = pct.StringFixed(4)
		contas[i].Rateio = append(contas[i].Rateio, l)
		contas[i].rateio = append(contas[i].rateio, linhaRateio{plano: l.PlanoContaID, centro: l.CentroCustoID, pct: pct})
		return nil
	}); err != nil {
		return err
	}
	for i := range contas {
		if len(contas[i].rateio) == 0 {
			continue
		}
		// a primeira linha é sempre a classificação principal da conta. Se não bate, a conta foi reclassificada por uma versão
		// sem rateio (volta de imagem): vale o que a pessoa gravou, não as linhas antigas
		if p := contas[i].rateio[0]; p.plano != contas[i].PlanoContaID || !num.IgualPtr(p.centro, contas[i].CentroCustoID) {
			contas[i].Rateio, contas[i].rateio = []LancamentoRateio{}, nil
			continue
		}
		pesos := make([]decimal.Decimal, len(contas[i].rateio))
		for j, r := range contas[i].rateio {
			pesos[j] = r.pct
		}
		for j, v := range repartir(contas[i].valor, pesos) {
			contas[i].Rateio[j].Valor = num.S2(v)
		}
	}
	return nil
}

// rateioFixaValeSQL é verdadeiro para a linha de conta_fixa_rateios (apelido x) de um rateio que ainda vale: a conta fixa existe
// e a primeira linha é a classificação principal dela (a mesma regra de preencherRateios).
const rateioFixaValeSQL = `EXISTS (SELECT 1 FROM contas_fixas cf JOIN conta_fixa_rateios p1 ON p1.conta_fixa_id = cf.id AND p1.ordem = 1
	AND p1.plano_conta_id = cf.plano_conta_id AND p1.centro_custo_id IS NOT DISTINCT FROM cf.centro_custo_id
	WHERE cf.id = x.conta_fixa_id AND cf.deleted_at IS NULL)`

// LimparRateiosFixosVencidos apaga, antes de excluir uma conta do plano ou um centro de custo (id), os rateios de conta fixa que a
// usam e já não valem: sobras de uma versão que reclassificava a conta sem mexer nas linhas (volta de imagem). Eles não são lidos
// nem geram fatura, mas a chave estrangeira prendia a conta e o centro até a conta fixa ser gravada de novo. Rateio que vale fica,
// e quem chama segue recusando a exclusão. O que sai fica registrado na auditoria da conta fixa; as faturas não mudam.
func LimparRateiosFixosVencidos(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	// trava as contas fixas antes de ler (mesma ordem de quem grava: conta fixa, depois plano), para não apagar um rateio recém-gravado
	if _, err := tx.Exec(ctx, `SELECT 1 FROM contas_fixas WHERE id IN (SELECT conta_fixa_id FROM conta_fixa_rateios WHERE plano_conta_id = $1 OR centro_custo_id = $1) ORDER BY id FOR UPDATE`, id); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT r.conta_fixa_id, p.codigo || ' ' || p.nome, coalesce(c.nome,''), r.percentual::text
		FROM conta_fixa_rateios r JOIN plano_contas p ON p.id = r.plano_conta_id LEFT JOIN centros_custo c ON c.id = r.centro_custo_id
		WHERE r.conta_fixa_id IN (SELECT x.conta_fixa_id FROM conta_fixa_rateios x
			WHERE (x.plano_conta_id = $1 OR x.centro_custo_id = $1) AND NOT `+rateioFixaValeSQL+`)
		ORDER BY r.conta_fixa_id, r.ordem`, id)
	if err != nil {
		return err
	}
	type linha struct {
		Plano      string `json:"plano_conta"`
		Centro     string `json:"centro_custo"`
		Percentual string `json:"percentual"`
	}
	var fixa uuid.UUID
	var l linha
	var ids []uuid.UUID
	velhos := map[uuid.UUID][]linha{}
	if _, err := pgx.ForEachRow(rows, []any{&fixa, &l.Plano, &l.Centro, &l.Percentual}, func() error {
		if velhos[fixa] == nil {
			ids = append(ids, fixa)
		}
		velhos[fixa] = append(velhos[fixa], l)
		return nil
	}); err != nil {
		return err
	}
	for _, f := range ids {
		if err := gravarRateioFixa(ctx, tx, f, nil); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "conta_fixa", f, "rateio_antigo_removido", map[string]any{"linhas": velhos[f]}); err != nil {
			return err
		}
	}
	return nil
}

// gravarRateioFixa substitui o rateio do modelo.
func gravarRateioFixa(ctx context.Context, tx pgx.Tx, id uuid.UUID, linhas []linhaRateio) error {
	if _, err := tx.Exec(ctx, `DELETE FROM conta_fixa_rateios WHERE conta_fixa_id = $1`, id); err != nil {
		return err
	}
	for i, l := range linhas {
		if _, err := tx.Exec(ctx, `INSERT INTO conta_fixa_rateios (tenant_id, conta_fixa_id, ordem, plano_conta_id, centro_custo_id, percentual)
			VALUES (app_tenant(), $1, $2, $3, $4, $5)`, id, i+1, l.plano, l.centro, l.pct); err != nil {
			return err
		}
	}
	return nil
}

// somar devolve base + n períodos (mês e ano respeitam o último dia do mês: 31/01 + 1 mês = 28/02).
func somar(base time.Time, n, intervalo int, unidade string) time.Time {
	k := n * intervalo
	switch unidade {
	case "dia":
		return base.AddDate(0, 0, k)
	case "semana":
		return base.AddDate(0, 0, 7*k)
	case "ano":
		k *= 12
	}
	return br.SomarMeses(base, k)
}

func (s *Service) ListarFixas(ctx context.Context, fl FiltroFixas) (PaginaFixas, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "ver")); err != nil {
		return PaginaFixas{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaFixas{Items: []ContaFixa{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes("f.deleted_at IS NULL")
		if lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID); err != nil {
			return err
		} else if filtrar {
			c.Add("f.loja_id = ANY(?)", lojas)
		}
		if fl.Situacao != "" {
			c.Add("f.situacao = ?", fl.Situacao)
		}
		if q := strings.TrimSpace(fl.Q); q != "" {
			c.Add(busca.SemAcento("f.descricao")+" LIKE ?", busca.Contem(busca.Norm(q))) // sem acento nem caixa
		}
		w := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM contas_fixas f WHERE `+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, fixaSelect+` WHERE `+w+` ORDER BY f.proximo_vencimento, f.descricao`+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		l, err := pgx.CollectRows(rows, lerFixa)
		if err != nil {
			return err
		}
		if err := preencherRateios(ctx, tx, l); err != nil {
			return err
		}
		for _, x := range l {
			out.Items = append(out.Items, x.ContaFixa)
		}
		return nil
	})
	return out, err
}

func (s *Service) ObterFixa(ctx context.Context, id uuid.UUID) (ContaFixa, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "ver")); err != nil {
		return ContaFixa{}, err
	}
	var out ContaFixa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarFixa(ctx, tx, id, false)
		out = x.ContaFixa
		return err
	})
	return out, err
}

// gerarFatura cria o lançamento a pagar da próxima ocorrência da conta fixa e avança a conta.
func gerarFatura(ctx context.Context, tx pgx.Tx, cf fixaRow) error {
	if cf.limiteAtingido() {
		return apperr.Conflict("Esta conta fixa já concluiu as repetições. Edite a repetição para reativá-la.")
	}
	sit, err := situacaoPendente(ctx, tx)
	if err != nil {
		return err
	}
	d := dados{rateio: cf.rateio, descricao: cf.Descricao, competencia: cf.competenciaDaProxima(), vencimento: cf.proximo, valor: cf.valor, desconto: cf.desconto, juros: cf.juros,
		pessoaID: cf.PessoaID, funcionarioID: cf.FuncionarioID, plano: cf.PlanoContaID, centro: cf.CentroCustoID, forma: cf.FormaPagamentoID, conta: cf.ContaBancariaID,
		obs: num.Nz(cf.Observacao), extras: map[string]any{}}
	id, numero, err := inserir(ctx, tx, novoLancamento{tipo: Pagar, loja: cf.loja, d: d, valor: cf.valor, desconto: cf.desconto, juros: cf.juros, vencimento: cf.proximo,
		parcela: 1, parcelas: 1, origem: "conta_fixa", contaFixaID: &cf.ID, situacao: sit})
	if err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "lancamento", id, "criado", map[string]any{"numero": numero, "conta_fixa": cf.Descricao}); err != nil {
		return err
	}
	gerados := cf.Gerados + 1
	proximo := somar(cf.primeiro, gerados, cf.Intervalo, cf.Unidade)
	situacao := cf.Situacao
	seguinte := cf
	seguinte.Gerados, seguinte.proximo = gerados, proximo
	if seguinte.limiteAtingido() {
		situacao = "encerrada"
	}
	if _, err := tx.Exec(ctx, `UPDATE contas_fixas SET gerados = $2, proximo_vencimento = $3, situacao = $4, updated_at = now() WHERE id = $1`, cf.ID, gerados, proximo, situacao); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "conta_fixa", cf.ID, "fatura_gerada", map[string]any{"lancamento": numero, "vencimento": cf.proximo.Format("2006-01-02")})
}

func (cf fixaRow) limiteAtingido() bool {
	return (cf.Repeticao == "vezes" && cf.RepeticaoVezes != nil && cf.Gerados >= *cf.RepeticaoVezes) ||
		(cf.Repeticao == "ate" && cf.ate != nil && cf.proximo.After(*cf.ate))
}

func (s *Service) validarFixa(ctx context.Context, tx pgx.Tx, in ContaFixaInput, f apperr.Fields) (fixaRow, error) {
	var x fixaRow
	var plano *uuid.UUID
	if in.PlanoContaID != uuid.Nil {
		plano = &in.PlanoContaID
	}
	li := LancamentoInput{Descricao: in.Descricao, Competencia: in.Competencia, Vencimento: in.ProximoVencimento, Valor: in.Valor, Desconto: in.Desconto, Juros: in.Juros,
		PessoaID: in.PessoaID, FuncionarioID: in.FuncionarioID, PlanoContaID: plano, CentroCustoID: in.CentroCustoID, Rateio: in.Rateio,
		FormaPagamentoID: in.FormaPagamentoID, ContaBancariaID: in.ContaBancariaID, Observacao: in.Observacao}
	d, err := s.validarDados(ctx, tx, Pagar, li, f)
	if err != nil {
		return x, err
	}
	x.Descricao, x.competencia, x.primeiro, x.proximo = d.descricao, d.competencia, d.vencimento, d.vencimento
	x.valor, x.desconto, x.juros = d.valor, d.desconto, d.juros
	x.PessoaID, x.FuncionarioID, x.PlanoContaID, x.CentroCustoID, x.FormaPagamentoID, x.ContaBancariaID = d.pessoaID, d.funcionarioID, d.plano, d.centro, d.forma, d.conta
	x.Observacao = strings.TrimSpace(in.Observacao)
	x.rateio = d.rateio
	if strings.TrimSpace(in.Competencia) != "" && (in.CompetenciaFixa == nil || *in.CompetenciaFixa) {
		x.competenciaIndice = new(int) // quem grava diz a que número de fatura ela se refere
	}
	x.Intervalo, x.Unidade, x.Repeticao = in.Intervalo, in.Unidade, in.Repeticao
	if x.Intervalo <= 0 {
		x.Intervalo = 1
	}
	if x.Unidade == "" {
		x.Unidade = "mes"
	}
	if x.Repeticao == "" {
		x.Repeticao = "sempre"
	}
	x.GerarDiasAntes = 5
	if in.GerarDiasAntes != nil {
		x.GerarDiasAntes = *in.GerarDiasAntes
	}
	switch x.Repeticao {
	case "vezes":
		if in.RepeticaoVezes <= 0 {
			f.Add("repeticao_vezes", "Informe quantas vezes a conta se repete.")
		} else {
			v := in.RepeticaoVezes
			x.RepeticaoVezes = &v
		}
	case "ate":
		x.ate = num.Data(f, "repeticao_ate", in.RepeticaoAte, true)
	}
	return x, nil
}

func (s *Service) CriarFixa(ctx context.Context, in ContaFixaInput) (ContaFixa, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return ContaFixa{}, err
	}
	var out ContaFixa
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		x, err := s.validarFixa(ctx, tx, in, f)
		if err != nil {
			return err
		}
		if x.ate != nil && x.ate.Before(x.primeiro) {
			f.Add("repeticao_ate", "A data final precisa ser depois do primeiro vencimento.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		x.ID, x.loja = uuid.Must(uuid.NewV7()), authctx.Atual(ctx).LojaID
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO contas_fixas (id, tenant_id, loja_id, descricao, competencia, valor, desconto, juros, pessoa_id, funcionario_id, plano_conta_id, centro_custo_id,
				forma_pagamento_id, conta_bancaria_id, intervalo, unidade, primeiro_vencimento, proximo_vencimento, gerar_dias_antes, repeticao, repeticao_vezes, repeticao_ate, observacao, created_by, competencia_indice)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16, $17, $18, $19, $20, $21, $22, $23)`,
			x.ID, x.loja, x.Descricao, x.competencia, x.valor, x.desconto, x.juros, x.PessoaID, x.FuncionarioID, x.PlanoContaID, x.CentroCustoID,
			x.FormaPagamentoID, x.ContaBancariaID, x.Intervalo, x.Unidade, x.primeiro, x.GerarDiasAntes, x.Repeticao, x.RepeticaoVezes, x.ate, num.Nz(x.Observacao), criador, x.competenciaIndice); err != nil {
			return err
		}
		if err := gravarRateioFixa(ctx, tx, x.ID, x.rateio); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "conta_fixa", x.ID, "criada", map[string]any{"descricao": x.Descricao}); err != nil {
			return err
		}
		if in.GerarAgora == nil || *in.GerarAgora {
			cf, err := carregarFixa(ctx, tx, x.ID, true)
			if err != nil {
				return err
			}
			if err := gerarFatura(ctx, tx, cf); err != nil {
				return err
			}
		}
		cf, err := carregarFixa(ctx, tx, x.ID, false)
		out = cf.ContaFixa
		return err
	})
	return out, err
}

func (s *Service) AtualizarFixa(ctx context.Context, id uuid.UUID, in ContaFixaInput) (ContaFixa, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "editar")); err != nil {
		return ContaFixa{}, err
	}
	var out ContaFixa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := carregarFixa(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, antes.AtualizadoEm); err != nil {
			return err
		}
		f := apperr.Fields{}
		x, err := s.validarFixa(ctx, tx, in, f)
		if err != nil {
			return err
		}
		if antes.Gerados > 0 && !x.primeiro.Equal(antes.primeiro) && !x.primeiro.Equal(antes.proximo) {
			f.Add("proximo_vencimento", "Já há faturas geradas; o vencimento delas não é alterado. Pause esta conta e crie outra, se preciso.")
		}
		x.primeiro = antes.primeiro // a série continua da mesma data base
		if antes.Gerados == 0 {
			x.primeiro = x.proximo
		}
		x.proximo = somar(x.primeiro, antes.Gerados, x.Intervalo, x.Unidade)
		x.Gerados = antes.Gerados
		if in.CompetenciaFixa == nil && antes.competenciaIndice == nil && x.competencia.Equal(antes.competencia) {
			x.competenciaIndice = nil // a data gravada voltou como veio: quem a devolve não está pedindo competência fixa
		}
		if x.competenciaIndice != nil {
			// a data informada é a da próxima fatura. Sem mexer nela (nem na recorrência), a âncora antiga fica: voltar
			// meses a partir de um dia 28 perderia o «fim de mês» de uma série começada no dia 31.
			*x.competenciaIndice = antes.Gerados
			if antes.competenciaIndice != nil && x.Intervalo == antes.Intervalo && x.Unidade == antes.Unidade && x.competencia.Equal(antes.competenciaDaProxima()) {
				x.competencia, x.competenciaIndice = antes.competencia, antes.competenciaIndice
			}
		}
		if x.ate != nil && x.ate.Before(x.primeiro) {
			f.Add("repeticao_ate", "A data final precisa ser depois do primeiro vencimento.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		situacao := antes.Situacao
		if x.limiteAtingido() {
			situacao = "encerrada"
		} else if situacao == "encerrada" {
			situacao = "ativa" // ampliou a repetição
		}
		if _, err := tx.Exec(ctx, `UPDATE contas_fixas SET descricao=$2, competencia=$3, valor=$4, desconto=$5, juros=$6, pessoa_id=$7, funcionario_id=$8, plano_conta_id=$9, centro_custo_id=$10,
				forma_pagamento_id=$11, conta_bancaria_id=$12, intervalo=$13, unidade=$14, primeiro_vencimento=$15, proximo_vencimento=$16, gerar_dias_antes=$17, repeticao=$18,
				repeticao_vezes=$19, repeticao_ate=$20, observacao=$21, situacao=$22, competencia_indice=$23, updated_at=now() WHERE id=$1`,
			id, x.Descricao, x.competencia, x.valor, x.desconto, x.juros, x.PessoaID, x.FuncionarioID, x.PlanoContaID, x.CentroCustoID, x.FormaPagamentoID, x.ContaBancariaID,
			x.Intervalo, x.Unidade, x.primeiro, x.proximo, x.GerarDiasAntes, x.Repeticao, x.RepeticaoVezes, x.ate, num.Nz(x.Observacao), situacao, x.competenciaIndice); err != nil {
			return err
		}
		if err := gravarRateioFixa(ctx, tx, id, x.rateio); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "conta_fixa", id, "atualizada", map[string]any{"descricao": x.Descricao}); err != nil {
			return err
		}
		cf, err := carregarFixa(ctx, tx, id, false)
		out = cf.ContaFixa
		return err
	})
	return out, err
}

// AlterarSituacaoFixa pausa (para de gerar) ou reativa uma conta fixa.
func (s *Service) AlterarSituacaoFixa(ctx context.Context, id uuid.UUID, pausar bool) (ContaFixa, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "editar")); err != nil {
		return ContaFixa{}, err
	}
	var out ContaFixa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarFixa(ctx, tx, id, true)
		if err != nil {
			return err
		}
		novo := "ativa"
		if pausar {
			novo = "pausada"
		}
		switch {
		case x.Situacao == "encerrada":
			return apperr.Conflict("Esta conta fixa já concluiu as repetições. Edite a repetição para reativá-la.")
		case x.Situacao == novo:
			return apperr.Conflict("A conta fixa já está " + novo + ".")
		}
		if _, err := tx.Exec(ctx, `UPDATE contas_fixas SET situacao = $2, updated_at = now() WHERE id = $1`, id, novo); err != nil {
			return err
		}
		acao := "reativada"
		if pausar {
			acao = "pausada"
		}
		if err := audit.Log(ctx, tx, "conta_fixa", id, acao, nil); err != nil {
			return err
		}
		x, err = carregarFixa(ctx, tx, id, false)
		out = x.ContaFixa
		return err
	})
	return out, err
}

func (s *Service) ExcluirFixa(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, permLanc(Pagar, "excluir")); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarFixa(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE contas_fixas SET deleted_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := gravarRateioFixa(ctx, tx, id, nil); err != nil { // o rateio só serve para gerar: não segura conta do plano
			return err
		}
		return audit.Log(ctx, tx, "conta_fixa", id, "excluida", map[string]any{"descricao": x.Descricao})
	})
}

// GerarAgora cria já a próxima fatura de uma conta fixa ativa, mesmo antes da data de geração.
func (s *Service) GerarAgora(ctx context.Context, id uuid.UUID) (ContaFixa, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return ContaFixa{}, err
	}
	var out ContaFixa
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		x, err := carregarFixa(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if x.Situacao != "ativa" {
			return apperr.Conflict("Só contas fixas ativas geram faturas.")
		}
		if x.limiteAtingido() {
			return apperr.Conflict("Esta conta fixa já concluiu as repetições. Edite a repetição para reativá-la.")
		}
		if err := gerarFatura(ctx, tx, x); err != nil {
			return db.ConflitoEmCampo(err, "proximo_vencimento", "Já existe uma fatura desta conta fixa para esse vencimento.", "periodo_fechado")
		}
		x, err = carregarFixa(ctx, tx, id, false)
		out = x.ContaFixa
		return err
	})
	return out, err
}

// GerarFixas cria as faturas que já chegaram na data de geração (vencimento - dias antes <= hoje) em todas as contas fixas ativas.
// Não há agendador no servidor: a tela de Contas a pagar chama esta rotina ao abrir.
func (s *Service) GerarFixas(ctx context.Context) (GeracaoFixas, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return GeracaoFixas{}, err
	}
	var out GeracaoFixas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM contas_fixas WHERE deleted_at IS NULL AND situacao = 'ativa' AND proximo_vencimento - gerar_dias_antes <= $1 ORDER BY proximo_vencimento`, br.HojeData())
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range ids {
			for i := 0; i < 24; i++ { // trava de segurança
				cf, err := carregarFixa(ctx, tx, id, true)
				if err != nil {
					return err
				}
				if cf.Situacao != "ativa" || cf.proximo.AddDate(0, 0, -cf.GerarDiasAntes).After(br.HojeData()) {
					break
				}
				if cf.limiteAtingido() {
					if _, err := tx.Exec(ctx, `UPDATE contas_fixas SET situacao = 'encerrada', updated_at = now() WHERE id = $1`, id); err != nil {
						return err
					}
					break
				}
				// OE-01: conta fixa cuja próxima fatura cai em período fechado fica parada (não derruba as demais);
				// a geração manual/na criação devolve 409.
				if err := conferirFechamento(ctx, tx, cf.competenciaDaProxima()); err != nil {
					if ap, ok := apperr.As(err); ok && ap.Code == "periodo_fechado" {
						break
					}
					return err
				}
				if err := gerarFatura(ctx, tx, cf); err != nil {
					return err
				}
				out.Gerados++
			}
		}
		return nil
	})
	return out, err
}
