package cupons

// O que o console do dono grava e lê dos cupons (plataforma/cupons.go autoriza, audita e chama). Só SQL e regras do próprio cupom.

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// CupomNitrous é um cupom na lista do console.
type CupomNitrous struct {
	ID         uuid.UUID `json:"id"`
	Codigo     string    `json:"codigo"`
	Tipo       string    `json:"tipo" enum:"percentual,valor,meses_gratis,preco_mantido,teste_ampliado,modulo_incluido,liberacao"`
	Descricao  string    `json:"descricao" doc:"O benefício, pronto para a tela"`
	Percentual string    `json:"percentual,omitempty"`
	Valor      string    `json:"valor,omitempty"`
	Meses      int       `json:"meses,omitempty"`
	Dias       int       `json:"dias,omitempty"`
	Servico    string    `json:"servico,omitempty"`
	Plano      string    `json:"plano,omitempty" doc:"Plano concedido pela liberação"`
	Ate        string    `json:"ate,omitempty" format:"date" doc:"Último dia do benefício"`
	SemPrazo   bool      `json:"sem_prazo"`
	Planos     []string  `json:"planos" doc:"Planos aceitos; vazio = todos"`
	ValidoDe   string    `json:"valido_de,omitempty" format:"date"`
	ValidoAte  string    `json:"valido_ate,omitempty" format:"date"`
	MaxUsos    int       `json:"max_usos,omitempty" doc:"Vazio = sem limite"`
	Usos       int       `json:"usos"`
	UmPorCNPJ  bool      `json:"um_por_cnpj"`
	Publico    string    `json:"publico" enum:"novas,todas"`
	Acumulavel bool      `json:"acumulavel"`
	Parceiro   string    `json:"parceiro,omitempty"`
	Estado     string    `json:"estado" enum:"ativo,pausado,encerrado"`
	Situacao   string    `json:"situacao" enum:"ativo,programado,vencido,esgotado,pausado,encerrado"`
	Versao     int       `json:"versao"`
	Link       string    `json:"link" doc:"Endereço do cadastro com o cupom preenchido"`
	CriadoEm   time.Time `json:"criado_em"`
}

// CupomNitrousEntrada cria ou edita um cupom. Valores em texto decimal com ponto.
type CupomNitrousEntrada struct {
	Codigo             string   `json:"codigo,omitempty" maxLength:"40" doc:"Vazio: o código é sorteado"`
	Tipo               string   `json:"tipo" enum:"percentual,valor,meses_gratis,preco_mantido,teste_ampliado,modulo_incluido,liberacao"`
	Percentual         string   `json:"percentual,omitempty" maxLength:"12"`
	Valor              string   `json:"valor,omitempty" maxLength:"16"`
	Meses              int      `json:"meses,omitempty"`
	Dias               int      `json:"dias,omitempty"`
	Servico            string   `json:"servico,omitempty" maxLength:"32"`
	Plano              string   `json:"plano,omitempty" maxLength:"32"`
	Ate                string   `json:"ate,omitempty" maxLength:"10" doc:"AAAA-MM-DD"`
	SemPrazo           bool     `json:"sem_prazo,omitempty"`
	Planos             []string `json:"planos,omitempty" required:"false" maxItems:"500"`
	ValidoDe           string   `json:"valido_de,omitempty" maxLength:"10"`
	ValidoAte          string   `json:"valido_ate,omitempty" maxLength:"10"`
	MaxUsos            int      `json:"max_usos,omitempty" doc:"0 = sem limite"`
	UmPorCNPJ          *bool    `json:"um_por_cnpj,omitempty" doc:"Padrão: sim (na liberação sem pagamento, não)"`
	Publico            string   `json:"publico,omitempty" enum:"novas,todas,"`
	Acumulavel         bool     `json:"acumulavel,omitempty"`
	Parceiro           string   `json:"parceiro,omitempty" maxLength:"80"`
	Motivo             string   `json:"motivo" maxLength:"300"`
	CodigoAutenticador string   `json:"codigo_autenticador,omitempty" maxLength:"12" doc:"Exigido na liberação sem pagamento"`
	Versao             int      `json:"versao,omitempty" doc:"Na edição: a versão que foi lida"`
}

// ResumoCuponsNitrous são os números do alto da tela.
type ResumoCuponsNitrous struct {
	Ativos        int `json:"ativos"`
	EmpresasCupom int `json:"empresas_com_cupom"`
	Liberadas     int `json:"liberadas_sem_pagamento"`
	VencemEmBreve int `json:"vencem_em_7_dias" doc:"Cupons ativos cuja validade termina nos próximos 7 dias"`
}

// CupomNitrousUso é um uso de um cupom por uma empresa.
type CupomNitrousUso struct {
	ID             uuid.UUID  `json:"id"`
	EmpresaID      uuid.UUID  `json:"empresa_id"`
	Empresa        string     `json:"empresa"`
	CNPJ           string     `json:"cnpj,omitempty"`
	Origem         string     `json:"origem" enum:"cadastro,console"`
	Descricao      string     `json:"descricao"`
	Desconto       string     `json:"desconto,omitempty" doc:"Desconto mensal em reais"`
	NaCobranca     bool       `json:"vale_na_cobranca"`
	Em             time.Time  `json:"em"`
	Inicio         string     `json:"inicio" format:"date"`
	Fim            string     `json:"fim,omitempty" format:"date"`
	RetiradoEm     *time.Time `json:"retirado_em,omitempty"`
	RetiradoMotivo string     `json:"retirado_motivo,omitempty"`
}

// FiltroCupons filtra a lista do console.
type FiltroCupons struct {
	Busca, Situacao, Tipo, Ordem string
	Desc                         bool
	Pagina, PorPagina            int
	// SemCodigo é para quem não pode conhecer o código (CD-44): a busca e a ordem também não o usam.
	SemCodigo bool
}

const (
	SituacaoAtivos     = "ativos"
	SituacaoPausados   = "pausados"
	SituacaoEncerrados = "encerrados"

	porPaginaPadrao = 25
	porPaginaTeto   = 200
)

var reCodigoEscolhido = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{3,31}$`)

// alfabeto sem as letras e números que se confundem (I, L, O, 0, 1).
const alfabeto = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// GerarCodigo sorteia um código; a liberação sem pagamento usa 12 caracteres, em grupos de quatro.
func GerarCodigo(tipo string) string {
	n := 8
	if tipo == iam.CupomLiberacao {
		n = 12
	}
	s := token.Codigo(n, alfabeto)
	grupos := make([]string, 0, n/4)
	for i := 0; i < n; i += 4 {
		grupos = append(grupos, s[i:i+4])
	}
	return strings.Join(grupos, "-")
}

// hojeDe é o dia de Brasília do instante, como AAAA-MM-DD.
func hojeDe(agora time.Time) string { return br.DataEm(agora) }

// Preparar confere a entrada e a deixa pronta para gravar: campos que o tipo não usa ficam vazios. anterior é o cupom que está sendo
// editado (nil na criação). O que depende do banco (plano e serviço do catálogo) é conferido em Conferencias.
func Preparar(f apperr.Fields, in *CupomNitrousEntrada, anterior *CupomNitrous, agora time.Time) {
	hoje := hojeDe(agora)
	in.Codigo = Normalizar(in.Codigo)
	in.Servico, in.Plano = strings.TrimSpace(in.Servico), strings.TrimSpace(in.Plano)
	in.Parceiro = strings.TrimSpace(in.Parceiro)
	f.SemControle("parceiro", in.Parceiro)

	liberacao := in.Tipo == iam.CupomLiberacao
	percentual, valor := in.Percentual, in.Valor
	meses, dias, servico, plano, ate, semPrazo := in.Meses, in.Dias, in.Servico, in.Plano, in.Ate, in.SemPrazo
	in.Percentual, in.Valor, in.Meses, in.Dias, in.Servico, in.Plano, in.Ate, in.SemPrazo = "", "", 0, 0, "", "", "", false

	duracaoEmMeses := func(max int, podeSemPrazo bool) {
		switch {
		case podeSemPrazo && semPrazo:
			in.SemPrazo = true
		case meses >= 1 && meses <= max:
			in.Meses = meses
		default:
			f.Add("meses", "Informe a duração, de 1 a "+strconv.Itoa(max)+" meses.")
		}
	}
	dataFutura := func(campo, s string) string {
		d, ok := br.ParseData(f, campo, s)
		if !ok {
			return ""
		}
		// a data que o cupom já tinha é aceita mesmo vencida: o resto dele continua editável
		if d.Format(br.LayoutData) < hoje && (anterior == nil || anterior.Ate != d.Format(br.LayoutData)) {
			f.Add(campo, "Informe uma data de hoje em diante.")
			return ""
		}
		return d.Format(br.LayoutData)
	}
	if anterior != nil && (anterior.Tipo == iam.CupomLiberacao) != liberacao {
		f.Add("tipo", "Crie um novo cupom para liberação sem pagamento.")
	}
	switch in.Tipo {
	case iam.CupomPercentual:
		d, err := decimal.NewFromString(percentual)
		if err != nil || !d.IsPositive() || d.GreaterThan(decimal.NewFromInt(100)) || !d.Equal(d.Round(3)) {
			f.Add("percentual", "Informe um percentual maior que 0 e até 100, com no máximo 3 casas.")
		} else {
			in.Percentual = d.String()
		}
		duracaoEmMeses(60, true)
	case iam.CupomValor:
		d, err := decimal.NewFromString(valor)
		if err != nil || !d.IsPositive() || d.GreaterThan(decimal.NewFromInt(1_000_000)) || !d.Equal(d.Round(2)) {
			f.Add("valor", "Informe um valor em reais maior que zero, com no máximo 2 casas.")
		} else {
			in.Valor = d.StringFixed(2)
		}
		duracaoEmMeses(60, true)
	case iam.CupomMesesGratis:
		duracaoEmMeses(24, false)
	case iam.CupomPrecoMantido:
		duracaoEmMeses(60, true)
	case iam.CupomTesteAmpliado:
		if dias < 1 || dias > 365 {
			f.Add("dias", "Informe o período de teste, de 1 a 365 dias.")
		}
		in.Dias = dias
	case iam.CupomModulo:
		in.Servico = servico
		if servico == "" {
			f.Add("servico", "Selecione o serviço incluído.")
		}
		if ate != "" && !semPrazo && meses == 0 {
			in.Ate = dataFutura("ate", ate)
		} else {
			duracaoEmMeses(60, true)
		}
	case iam.CupomLiberacao:
		in.Plano = plano
		if plano == "" {
			f.Add("plano", "Selecione o plano liberado.")
		}
		switch {
		case semPrazo:
			in.SemPrazo = true
		case ate != "":
			in.Ate = dataFutura("ate", ate)
		default:
			f.Add("ate", "Informe até quando a liberação vale, ou marque sem prazo.")
		}
	default:
		f.Add("tipo", "Selecione o benefício.")
	}

	if liberacao {
		// uso único, sorteado e sem lista de planos: quem libera é o plano do cupom
		if in.Codigo != "" && (anterior == nil || in.Codigo != anterior.Codigo) {
			f.Add("codigo", "O código da liberação sem pagamento é sempre sorteado.")
		}
		in.MaxUsos, in.Planos = 1, nil
	} else if in.Codigo != "" && anterior == nil && !reCodigoEscolhido.MatchString(in.Codigo) {
		f.Add("codigo", "Use de 4 a 32 letras, números ou hífen.")
	}
	if anterior != nil && in.Codigo != "" && in.Codigo != anterior.Codigo {
		f.Add("codigo", "O código não pode ser alterado.")
	}
	if in.MaxUsos < 0 || in.MaxUsos > 100_000 {
		f.Add("max_usos", "Informe de 1 a 100.000 usos, ou deixe em branco.")
	}
	if in.UmPorCNPJ == nil {
		v := !liberacao
		in.UmPorCNPJ = &v
	}
	if in.Publico == "" {
		in.Publico = "novas"
	}
	if texto.CabeLista(f, "planos", len(in.Planos), texto.MaxOpcoes, "A lista de planos") && in.Planos == nil {
		in.Planos = []string{}
	}
	data := func(campo, s string) string {
		if s == "" {
			return ""
		}
		d, ok := br.ParseData(f, campo, s)
		if !ok {
			return ""
		}
		return d.Format(br.LayoutData)
	}
	in.ValidoDe, in.ValidoAte = data("valido_de", in.ValidoDe), data("valido_ate", in.ValidoAte)
	if in.ValidoAte != "" && in.ValidoAte < hoje && (anterior == nil || anterior.ValidoAte != in.ValidoAte) {
		f.Add("valido_ate", "Informe uma data de hoje em diante.")
	}
	if in.ValidoDe != "" && in.ValidoAte != "" && in.ValidoDe > in.ValidoAte {
		f.Add("valido_ate", "A validade final não pode ser anterior à inicial.")
	}
}

// BeneficioMudou diz se a edição troca o que o cupom concede (bloqueado depois do primeiro uso).
func BeneficioMudou(a CupomNitrous, in CupomNitrousEntrada) bool {
	iguais := func(x, y string) bool {
		dx, ex := decimal.NewFromString(x)
		dy, ey := decimal.NewFromString(y)
		return (x == y) || (ex == nil && ey == nil && dx.Equal(dy))
	}
	return a.Tipo != in.Tipo || !iguais(a.Percentual, in.Percentual) || !iguais(a.Valor, in.Valor) || a.Meses != in.Meses || a.Dias != in.Dias ||
		a.Servico != in.Servico || a.Plano != in.Plano || a.Ate != in.Ate || a.SemPrazo != in.SemPrazo
}

// Conferencias confere o que depende do catálogo.
func Conferencias(ctx context.Context, tx pgx.Tx, f apperr.Fields, in CupomNitrousEntrada) error {
	existe := func(sql, arg string) (ok bool, err error) {
		err = tx.QueryRow(ctx, sql, arg).Scan(&ok)
		return ok, err
	}
	if in.Servico != "" {
		ok, err := existe(`SELECT EXISTS (SELECT 1 FROM plataforma_servicos WHERE codigo = $1 AND ativo)`, in.Servico)
		if err != nil {
			return err
		}
		if !ok {
			f.Add("servico", "Selecione um serviço ativo do catálogo.")
		}
	}
	if in.Plano != "" {
		ok, err := existe(`SELECT EXISTS (SELECT 1 FROM plataforma_planos WHERE codigo = $1 AND ativo)`, in.Plano)
		if err != nil {
			return err
		}
		if !ok {
			f.Add("plano", "Selecione um plano ativo.")
		}
	}
	for _, p := range in.Planos {
		ok, err := existe(`SELECT EXISTS (SELECT 1 FROM plataforma_planos WHERE codigo = $1)`, p)
		if err != nil {
			return err
		}
		if !ok {
			f.Add("planos", "Selecione planos do catálogo.")
		}
	}
	return nil
}

func nulo(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func zeroNulo(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func (in CupomNitrousEntrada) valores() []any {
	return []any{in.Tipo, nulo(in.Percentual), nulo(in.Valor), zeroNulo(in.Meses), zeroNulo(in.Dias), nulo(in.Servico), nulo(in.Plano),
		nulo(in.Ate), in.SemPrazo, in.Planos, nulo(in.ValidoDe), nulo(in.ValidoAte), zeroNulo(in.MaxUsos), *in.UmPorCNPJ, in.Publico, in.Acumulavel, in.Parceiro}
}

const colunasDoBeneficio = `tipo, percentual, valor, meses, dias, servico, plano, ate, sem_prazo, planos, valido_de, valido_ate, max_usos, um_por_cnpj, publico, acumulavel, parceiro`

// Inserir grava um cupom novo. Código repetido é o erro do campo «codigo».
func Inserir(ctx context.Context, tx pgx.Tx, codigo string, in CupomNitrousEntrada, agora time.Time) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	args := append([]any{id, codigo, agora}, in.valores()...)
	tag, err := tx.Exec(ctx, `INSERT INTO plataforma_cupons (id, codigo, criado_em, atualizado_em, `+colunasDoBeneficio+`)
		VALUES ($1,$2,$3,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20) ON CONFLICT (codigo) DO NOTHING`, args...)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperr.Invalid(map[string]string{"codigo": "Já existe um cupom com este código."})
	}
	return id, err
}

// Atualizar grava a edição, se a versão lida ainda vale.
func Atualizar(ctx context.Context, tx pgx.Tx, id uuid.UUID, versao int, in CupomNitrousEntrada, agora time.Time) error {
	args := append([]any{id, versao, agora}, in.valores()...)
	tag, err := tx.Exec(ctx, `UPDATE plataforma_cupons SET (atualizado_em, versao, `+colunasDoBeneficio+`) =
		($3, versao + 1, $4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20) WHERE id = $1 AND versao = $2`, args...)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErroVersao()
	}
	return err
}

// ErroVersao é o 409 de duas abas.
func ErroVersao() error {
	return apperr.Conflict("O cupom foi alterado em outra sessão. Atualize a página e tente novamente.")
}

const colunasCupom = `c.id, c.codigo, c.tipo, coalesce(c.percentual::text, ''), coalesce(c.valor::text, ''), coalesce(c.meses, 0), coalesce(c.dias, 0),
	coalesce(c.servico, ''), coalesce(s.nome, ''), coalesce(c.plano, ''), coalesce(p.nome, ''), coalesce(to_char(c.ate, 'YYYY-MM-DD'), ''), c.sem_prazo, c.planos,
	coalesce(to_char(c.valido_de, 'YYYY-MM-DD'), ''), coalesce(to_char(c.valido_ate, 'YYYY-MM-DD'), ''), coalesce(c.max_usos, 0),
	(SELECT count(*)::int FROM plataforma_cupom_usos u WHERE u.cupom_id = c.id), c.um_por_cnpj, c.publico, c.acumulavel, c.parceiro, c.estado, c.versao, c.criado_em`

const deCupons = ` FROM plataforma_cupons c LEFT JOIN plataforma_servicos s ON s.codigo = c.servico LEFT JOIN plataforma_planos p ON p.codigo = c.plano `

func lerCupom(r pgx.CollectableRow, hoje, appURL string) (CupomNitrous, error) {
	var x CupomNitrous
	var servicoNome, planoNome string
	err := r.Scan(&x.ID, &x.Codigo, &x.Tipo, &x.Percentual, &x.Valor, &x.Meses, &x.Dias, &x.Servico, &servicoNome, &x.Plano, &planoNome, &x.Ate, &x.SemPrazo, &x.Planos,
		&x.ValidoDe, &x.ValidoAte, &x.MaxUsos, &x.Usos, &x.UmPorCNPJ, &x.Publico, &x.Acumulavel, &x.Parceiro, &x.Estado, &x.Versao, &x.CriadoEm)
	if x.Planos == nil {
		x.Planos = []string{}
	}
	x.Situacao = situacaoDe(x, hoje)
	x.Descricao = descrever(termos{Tipo: x.Tipo, Percentual: x.Percentual, Valor: x.Valor, Meses: x.Meses, Dias: x.Dias, Servico: x.Servico, ServicoNome: servicoNome,
		Plano: x.Plano, PlanoNome: planoNome, Ate: x.Ate, SemPrazo: x.SemPrazo})
	x.Link = Link(appURL, x.Codigo)
	return x, err
}

// Link é o endereço do cadastro com o cupom. O código vai no fragmento, que não chega ao servidor nem aos logs.
func Link(appURL, codigo string) string {
	return strings.TrimRight(appURL, "/") + "/cadastro#cupom=" + codigo
}

func situacaoDe(c CupomNitrous, hoje string) string {
	switch {
	case c.Estado != "ativo":
		return c.Estado
	case c.ValidoAte != "" && c.ValidoAte < hoje:
		return "vencido"
	case c.MaxUsos > 0 && c.Usos >= c.MaxUsos:
		return "esgotado"
	case c.ValidoDe != "" && c.ValidoDe > hoje:
		return "programado"
	}
	return "ativo"
}

// condicaoUtilizavel é o cupom que ainda pode ser resgatado (hoje ou depois). $1 é o dia de Brasília.
const condicaoUtilizavel = `(c.estado = 'ativo' AND (c.valido_ate IS NULL OR c.valido_ate >= ?::date)
	AND (c.max_usos IS NULL OR (SELECT count(*) FROM plataforma_cupom_usos u WHERE u.cupom_id = c.id) < c.max_usos))`

var ordensCupom = map[string]string{"": "c.criado_em", "criado_em": "c.criado_em", "codigo": "c.codigo", "valido_ate": "c.valido_ate"}

// Listar devolve a página de cupons.
func Listar(ctx context.Context, tx pgx.Tx, f FiltroCupons, agora time.Time, appURL string) ([]CupomNitrous, int, db.Janela, error) {
	j := db.NovaJanela(f.Pagina, f.PorPagina, porPaginaPadrao, porPaginaTeto)
	hoje := hojeDe(agora)
	c := db.NovasCondicoes()
	if f.Busca != "" {
		if f.SemCodigo {
			c.Add("c.parceiro ILIKE ?", db.Contem(f.Busca))
		} else {
			c.Add("(c.codigo ILIKE ? OR c.parceiro ILIKE ?)", db.Contem(f.Busca))
		}
	}
	if f.Tipo != "" {
		c.Add("c.tipo = ?", f.Tipo)
	}
	switch f.Situacao {
	case SituacaoAtivos:
		c.Add(condicaoUtilizavel, hoje)
	case SituacaoPausados:
		c.Raw("c.estado = 'pausado'")
	case SituacaoEncerrados:
		c.Add("c.estado <> 'pausado' AND NOT "+condicaoUtilizavel, hoje)
	}
	var total int
	// x:ok sql: as condições são literais do código; os valores vão como parâmetros
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_cupons c `+c.Clausula(), c.Args...).Scan(&total); err != nil {
		return nil, 0, j, err
	}
	coluna, ok := ordensCupom[f.Ordem]
	if !ok || (f.SemCodigo && f.Ordem == "codigo") {
		coluna = "c.criado_em"
	}
	sentido := " " + db.Direcao(f.Desc)
	// x:ok sql: coluna de lista fechada; LIMIT e OFFSET são inteiros da Janela
	rows, err := tx.Query(ctx, `SELECT `+colunasCupom+deCupons+c.Clausula()+` ORDER BY `+coluna+sentido+` NULLS LAST, c.id`+sentido+j.SQL(), c.Args...)
	if err != nil {
		return nil, 0, j, err
	}
	itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CupomNitrous, error) { return lerCupom(r, hoje, appURL) })
	return itens, total, j, err
}

// Ler devolve um cupom. Com travar, segura a linha até o fim da transação (a mesma trava do resgate).
func Ler(ctx context.Context, tx pgx.Tx, id uuid.UUID, agora time.Time, appURL string, travar bool) (CupomNitrous, error) {
	if travar {
		if err := tx.QueryRow(ctx, `SELECT id FROM plataforma_cupons WHERE id = $1 FOR UPDATE`, id).Scan(new(uuid.UUID)); errors.Is(err, pgx.ErrNoRows) {
			return CupomNitrous{}, apperr.NotFound("Cupom")
		} else if err != nil {
			return CupomNitrous{}, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT `+colunasCupom+deCupons+`WHERE c.id = $1`, id) // x:ok sql: colunas constantes
	if err != nil {
		return CupomNitrous{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, func(r pgx.CollectableRow) (CupomNitrous, error) { return lerCupom(r, hojeDe(agora), appURL) })
	if errors.Is(err, pgx.ErrNoRows) {
		return x, apperr.NotFound("Cupom")
	}
	return x, err
}

// Resumo são os números da tela.
func Resumo(ctx context.Context, tx pgx.Tx, agora time.Time) (r ResumoCuponsNitrous, err error) {
	hoje := hojeDe(agora)
	c := db.NovasCondicoes()
	c.Add(condicaoUtilizavel, hoje)
	cond := strings.TrimPrefix(c.Clausula(), "WHERE ")
	// x:ok sql: condição constante; o dia vai como parâmetro $1
	err = tx.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE c.valido_ate <= $1::date + 7)::int FROM plataforma_cupons c WHERE `+cond, c.Args...).
		Scan(&r.Ativos, &r.VencemEmBreve)
	if err != nil {
		return r, err
	}
	err = tx.QueryRow(ctx, `SELECT count(DISTINCT empresa_id)::int,
		count(DISTINCT empresa_id) FILTER (WHERE beneficio ->> 'tipo' = 'liberacao' AND (fim IS NULL OR fim >= $1::date))::int
		FROM plataforma_cupom_usos WHERE retirado_em IS NULL`, hoje).Scan(&r.EmpresasCupom, &r.Liberadas)
	return r, err
}

// Usos devolve a página de usos de um cupom, do mais novo ao mais antigo.
func Usos(ctx context.Context, tx pgx.Tx, cupom uuid.UUID, pagina, porPagina int) ([]CupomNitrousUso, int, db.Janela, error) {
	j := db.NovaJanela(pagina, porPagina, porPaginaPadrao, porPaginaTeto)
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_cupom_usos WHERE cupom_id = $1`, cupom).Scan(&total); err != nil {
		return nil, 0, j, err
	}
	// x:ok sql: LIMIT e OFFSET são inteiros da Janela
	rows, err := tx.Query(ctx, `SELECT `+colunasUso+deUsos+`WHERE u.cupom_id = $1 ORDER BY u.em DESC, u.id DESC`+j.SQL(), cupom)
	if err != nil {
		return nil, 0, j, err
	}
	itens, err := pgx.CollectRows(rows, lerUso)
	return itens, total, j, err
}

// LerUso devolve um uso.
func LerUso(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CupomNitrousUso, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasUso+deUsos+`WHERE u.id = $1`, id) // x:ok sql: colunas constantes
	if err != nil {
		return CupomNitrousUso{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerUso)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, apperr.NotFound("Uso do cupom")
	}
	return x, err
}

const (
	colunasUso = `u.id, u.empresa_id, coalesce(t.nome, ''), coalesce(u.cnpj, ''), u.origem, u.beneficio, u.em, to_char(u.inicio, 'YYYY-MM-DD'),
		coalesce(to_char(u.fim, 'YYYY-MM-DD'), ''), u.retirado_em, coalesce(u.retirado_motivo, '')`
	deUsos = ` FROM plataforma_cupom_usos u LEFT JOIN app_console_tenants() t ON t.id = u.empresa_id `
)

func lerUso(r pgx.CollectableRow) (CupomNitrousUso, error) {
	var x CupomNitrousUso
	var b termos
	err := r.Scan(&x.ID, &x.EmpresaID, &x.Empresa, &x.CNPJ, &x.Origem, &b, &x.Em, &x.Inicio, &x.Fim, &x.RetiradoEm, &x.RetiradoMotivo)
	x.Descricao, x.Desconto, x.NaCobranca = descrever(b), b.Desconto, naCobranca(b.Tipo)
	return x, err
}

// ResultadoConsole é o que as funções do console (migration 2760) respondem.
type ResultadoConsole struct {
	OK         bool      `json:"ok"`
	Motivo     string    `json:"motivo"`
	Codigo     string    `json:"codigo"` // o cupom que precisa ser retirado antes
	EmpresaID  uuid.UUID `json:"empresa_id"`
	CupomID    uuid.UUID `json:"cupom_id"`
	Restaurado bool      `json:"restaurado"`
}

// Aplicar concede o cupom a uma empresa existente, na transação do console.
func Aplicar(ctx context.Context, tx pgx.Tx, empresa uuid.UUID, codigo string, agora time.Time) error {
	r, err := avaliacao(ctx, tx, `SELECT app_console_cupom_aplicar($1,$2,$3)`, empresa, codigo, agora)
	if err != nil || r.OK {
		return err
	}
	campo := func(msg string) error { return apperr.Invalid(map[string]string{"empresa_id": msg}) }
	switch r.Motivo {
	case motivoCNPJObrigatorio:
		return campo("A empresa não tem CNPJ cadastrado, e este cupom exige CNPJ.")
	case motivoCNPJUsado:
		return campo("O CNPJ desta empresa já utilizou este cupom.")
	case "ja_usado":
		return campo("A empresa já utilizou este cupom.")
	case "acumulo":
		return campo("A empresa tem outro cupom em vigor que não permite acumular.")
	case "so_teste":
		return campo("O período de teste ampliado vale somente para empresa em teste.")
	case "ativa":
		return campo("A liberação sem pagamento vale somente para empresa em teste.")
	case motivoTesteMenor:
		return campo(msgTesteMenor)
	case "empresa":
		return campo("Empresa suspensa ou cancelada não recebe cupom.")
	}
	return apperr.Conflict("O cupom não é válido para esta empresa: confira a situação, a validade, o público e os planos aceitos.")
}

// Retirar desfaz o benefício de um uso. Devolve o que aconteceu (Restaurado = false: a empresa mudou depois e ficou como está).
func Retirar(ctx context.Context, tx pgx.Tx, uso uuid.UUID, agora time.Time, quem uuid.UUID, motivo string) (ResultadoConsole, error) {
	var cru []byte
	var r ResultadoConsole
	if err := tx.QueryRow(ctx, `SELECT app_console_cupom_retirar($1,$2,$3,$4)`, uso, agora, quem, motivo).Scan(&cru); err != nil {
		return r, err
	}
	if err := json.Unmarshal(cru, &r); err != nil {
		return r, err
	}
	switch {
	case r.OK:
		return r, nil
	case r.Motivo == "ordem":
		return r, apperr.Conflict("Retire primeiro o benefício do cupom " + r.Codigo + ", aplicado depois deste.")
	case r.Motivo == "ja_retirado":
		return r, apperr.Conflict("O benefício já foi retirado.")
	}
	return r, apperr.NotFound("Uso do cupom")
}
