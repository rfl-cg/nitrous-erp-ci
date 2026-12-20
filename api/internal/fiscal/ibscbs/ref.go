package ibscbs

import (
	"context"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// Ids dos tributos em rtc_tributo (os mesmos da Receita).
const (
	TributoIS     = 1
	TributoCBS    = 2
	TributoIBSUF  = 3
	TributoIBSMun = 4
)

// Vig é a vigência de uma linha: datas ISO (AAAA-MM-DD); Fim vazio = sem fim.
type Vig struct{ Ini, Fim string }

// Vale diz se a vigência cobre a data (AAAA-MM-DD).
func (v Vig) Vale(data string) bool { return v.Ini <= data && (v.Fim == "" || data <= v.Fim) }

type Situacao struct {
	ID                                                                                 int
	CST, Descricao                                                                     string
	GIBSCBS, GIBSCBSMono, GRed, GDif, GTransfCred, GCredPresIBSZFM, GAjusteCompetencia bool
	Vig
}

type Tratamento struct {
	ID                                                                                                int
	Descricao                                                                                         string
	ExprAliquota, ExprAliquotaEfetiva, ExprBase, ExprCalculado, ExprDevido, ExprPercDif, ExprValorDif string
	PossuiReducao, ExigeDesoneracao, PossuiAjuste, PossuiMonofasia, IncompativelSuspensao             bool
	Vig
}

type Classificacao struct {
	ID                                              int
	Codigo, Descricao, Memoria, TipoAliquota, Anexo string
	SituacaoID                                      int
	TpRBSN                                          int // tipo de receita bruta do Simples Nacional
	GCredPresOper, GMono, GEstornoCred              bool
	Vig
}

type vinculo struct {
	A, B int
	Vig
}

type reducao struct {
	ClassID, TributoID int
	Valor              decimal.Decimal
	Vig
}

type aliquota struct {
	ID, TributoID, ClassID int // ClassID 0 = sem classificação (alíquota nacional)
	Valor                  decimal.Decimal
	Vig
}

type padrao struct {
	UF, Municipio, RefID int
	Forma                string
	Valor                decimal.Decimal
	Vig
}

type fundamento struct {
	ClassID      int
	Curto, Texto string
	Vig
}

type ncmApl struct {
	ID, ClassID int
	NCM         string
	Vig
}

type excNCM struct {
	NcmAplID int
	NCM      string
	Vig
}

type nbsClassif struct {
	Lista, NBS             string
	IndOpID, ClassID       int
	PsOnerosa, AdqExterior bool
	Vig
}

// TipoDFE é uma linha de rtc_tipo_dfe (NF-e = modelo 55, NFC-e = 65, NFS-e = 99 na Receita; ver rtc_tipo_dfe).
type TipoDFE struct {
	ID     int
	Sigla  string
	Modelo int
	Vig
}

// Referencia é um retrato (somente leitura) das tabelas rtc_* do banco. Carregue uma vez e compartilhe entre goroutines.
type Referencia struct {
	Versao string

	Situacoes      map[int]*Situacao
	Tratamentos    map[int]*Tratamento
	Classificacoes map[int]*Classificacao
	classPorCod    map[string][]*Classificacao
	tratClass      []vinculo   // A = classificação, B = tratamento
	tributoSit     []vinculo   // A = situação, B = tributo
	tributoVig     map[int]Vig // vigência de cada tributo (rtc_tributo)
	reducoes       []reducao
	aliqRef        []aliquota // ClassID não usado
	adValorem      []aliquota
	adValoremNCM   []adVal // ad valorem por NCM (prefixo)
	adValoremNBS   []adVal
	// Imposto Seletivo: a incidência é a existência do registro de alíquota (ad valorem por NCM, ad rem por NCM ou ad valorem por NBS), como a
	// Receita (existeIncidenciaImpostoSeletivo). Cada lista tem as suas exceções, que apontam para a linha do produto/serviço.
	isProdutos    []isProduto // rtc_aliquota_ad_valorem_produto do tributo IS
	isExcecoes    []isExcecao
	isAdRem       []isProduto // rtc_aliquota_ad_rem_produto do tributo IS
	isAdRemExc    []isExcecao
	isServicos    []isProduto // rtc_aliquota_ad_valorem_servico do tributo IS (NBS no campo NCM)
	isServicosExc []isExcecao
	ncmExiste     map[string]bool // rtc_ncm: a Receita só trata o NCM de 8 dígitos que existe na tabela
	nbsExiste     map[string]bool // rtc_nbs
	padroes       []padrao
	fundamentos   []fundamento
	ncmAplic      []ncmApl
	excNCM        []excNCM
	ufCodigo      map[string]int
	TiposDFE      []TipoDFE
	tipoDFEClass  []vinculo // A = classificação, B = tipo DF-e
	nbsClass      []nbsClassif
	indicadores   []indicador
	sn            snRef
}

type indicador struct {
	ID                  int
	Codigo, Tipo, Local string
	Vig
}

// isProduto é um NCM (prefixo) ou NBS sujeito ao Imposto Seletivo; isExcecao tira dele um código (rtc_excecao_ad_valorem_produto e afins).
type isProduto struct {
	ID  int
	NCM string
	Vig
}

type isExcecao struct {
	ProdutoID int
	NCM       string
	Vig
}

type adVal struct {
	AdValoremID int
	Codigo      string
	Vig
}

// Consultador é o que Carregar precisa do banco (um *pgxpool.Pool serve). As tabelas rtc_* são globais: sem RLS.
type Consultador interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func varre(ctx context.Context, q Consultador, sql string, f func(pgx.Rows) error) error {
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return fmt.Errorf("ler %s: %w", sql[:min(60, len(sql))], err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// d(col) e v(ini, fim) escrevem as datas como texto ISO (fim nulo vira vazio).
func vg(ini, fim string) string {
	return "to_char(" + ini + ",'YYYY-MM-DD'), COALESCE(to_char(" + fim + ",'YYYY-MM-DD'), '')"
}

// Carregar lê as tabelas rtc_* inteiras (algumas centenas de linhas; ~15 mil ao todo).
func Carregar(ctx context.Context, q Consultador) (*Referencia, error) {
	r := &Referencia{Situacoes: map[int]*Situacao{}, Tratamentos: map[int]*Tratamento{}, Classificacoes: map[int]*Classificacao{},
		classPorCod: map[string][]*Classificacao{}, ufCodigo: map[string]int{}, tributoVig: map[int]Vig{}, ncmExiste: map[string]bool{}, nbsExiste: map[string]bool{}}
	passos := []struct {
		sql string
		f   func(pgx.Rows) error
	}{
		{`SELECT fonte || ' ' || versao || ' (' || data_versao || ', ' || ultima_migration || ')' FROM rtc_versao_base ORDER BY fonte`, func(rw pgx.Rows) error {
			var s string
			err := rw.Scan(&s)
			if r.Versao != "" {
				r.Versao += "; "
			}
			r.Versao += s
			return err
		}},
		{`SELECT id, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_tributo`, func(rw pgx.Rows) error {
			var id int
			var v Vig
			err := rw.Scan(&id, &v.Ini, &v.Fim)
			r.tributoVig[id] = v
			return err
		}},
		{`SELECT id, cst, descricao, ` + vg("inicio_vigencia", "fim_vigencia") + `, ind_gibscbs, ind_gibscbsmono, ind_gred, ind_gdif, ind_gtransfcred, ind_gcredpresibszfm, ind_gajustecompet FROM rtc_situacao_tributaria`, func(rw pgx.Rows) error {
			s := &Situacao{}
			err := rw.Scan(&s.ID, &s.CST, &s.Descricao, &s.Ini, &s.Fim, &s.GIBSCBS, &s.GIBSCBSMono, &s.GRed, &s.GDif, &s.GTransfCred, &s.GCredPresIBSZFM, &s.GAjusteCompetencia)
			r.Situacoes[s.ID] = s
			return err
		}},
		{`SELECT id, descricao, COALESCE(expressao_aliquota,''), COALESCE(expressao_aliquota_efetiva,''), expressao_base_calculo, expressao_tributo_calculado, COALESCE(expressao_tributo_devido,''), COALESCE(expressao_percentual_diferimento,''), COALESCE(expressao_valor_diferimento,''), possui_percentual_reducao, exige_grupo_desoneracao, possui_ajuste, possui_monofasia, incompativel_com_suspensao, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_tratamento_tributario`, func(rw pgx.Rows) error {
			t := &Tratamento{}
			err := rw.Scan(&t.ID, &t.Descricao, &t.ExprAliquota, &t.ExprAliquotaEfetiva, &t.ExprBase, &t.ExprCalculado, &t.ExprDevido, &t.ExprPercDif, &t.ExprValorDif, &t.PossuiReducao, &t.ExigeDesoneracao, &t.PossuiAjuste, &t.PossuiMonofasia, &t.IncompativelSuspensao, &t.Ini, &t.Fim)
			r.Tratamentos[t.ID] = t
			return err
		}},
		{`SELECT id, codigo, descricao, memoria_calculo, tipo_aliquota, COALESCE(anexo,''), situacao_id, tprbsn, ind_gcredpresoper, (ind_gmonopadrao OR ind_gmonoreten OR ind_gmonoret OR ind_gmonodif), ind_gestornocred, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_classificacao_tributaria ORDER BY id`, func(rw pgx.Rows) error {
			c := &Classificacao{}
			err := rw.Scan(&c.ID, &c.Codigo, &c.Descricao, &c.Memoria, &c.TipoAliquota, &c.Anexo, &c.SituacaoID, &c.TpRBSN, &c.GCredPresOper, &c.GMono, &c.GEstornoCred, &c.Ini, &c.Fim)
			r.Classificacoes[c.ID] = c
			r.classPorCod[c.Codigo] = append(r.classPorCod[c.Codigo], c)
			return err
		}},
		{`SELECT situacao_id, tributo_id, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_tributo_situacao`, func(rw pgx.Rows) error {
			var v vinculo
			err := rw.Scan(&v.A, &v.B, &v.Ini, &v.Fim)
			r.tributoSit = append(r.tributoSit, v)
			return err
		}},
		{`SELECT classificacao_id, tratamento_id, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_tratamento_classificacao`, func(rw pgx.Rows) error {
			var v vinculo
			err := rw.Scan(&v.A, &v.B, &v.Ini, &v.Fim)
			r.tratClass = append(r.tratClass, v)
			return err
		}},
		{`SELECT classificacao_id, tributo_id, valor::text, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_percentual_reducao`, func(rw pgx.Rows) error {
			var x reducao
			var s string
			err := rw.Scan(&x.ClassID, &x.TributoID, &s, &x.Ini, &x.Fim)
			x.Valor = num.DecOuZero(s)
			r.reducoes = append(r.reducoes, x)
			return err
		}},
		{`SELECT id, tributo_id, valor::text, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_aliquota_referencia`, func(rw pgx.Rows) error {
			var x aliquota
			var s string
			err := rw.Scan(&x.ID, &x.TributoID, &s, &x.Ini, &x.Fim)
			x.Valor = num.DecOuZero(s)
			r.aliqRef = append(r.aliqRef, x)
			return err
		}},
		{`SELECT COALESCE(municipio_codigo,0), COALESCE(uf_codigo,0), aliquota_referencia_id, forma_aplicacao, valor::text, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_aliquota_padrao`, func(rw pgx.Rows) error {
			var x padrao
			var s string
			err := rw.Scan(&x.Municipio, &x.UF, &x.RefID, &x.Forma, &s, &x.Ini, &x.Fim)
			x.Valor = num.DecOuZero(s)
			r.padroes = append(r.padroes, x)
			return err
		}},
		{`SELECT id, tributo_id, COALESCE(classificacao_id,0), valor::text, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_aliquota_ad_valorem`, func(rw pgx.Rows) error {
			var x aliquota
			var s string
			err := rw.Scan(&x.ID, &x.TributoID, &x.ClassID, &s, &x.Ini, &x.Fim)
			x.Valor = num.DecOuZero(s)
			r.adValorem = append(r.adValorem, x)
			return err
		}},
		{`SELECT aliquota_ad_valorem_id, ncm_codigo, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_aliquota_ad_valorem_produto`, func(rw pgx.Rows) error {
			var x adVal
			err := rw.Scan(&x.AdValoremID, &x.Codigo, &x.Ini, &x.Fim)
			r.adValoremNCM = append(r.adValoremNCM, x)
			return err
		}},
		{`SELECT p.id, p.ncm_codigo, ` + vg("p.inicio_vigencia", "p.fim_vigencia") + ` FROM rtc_aliquota_ad_valorem_produto p JOIN rtc_aliquota_ad_valorem v ON v.id = p.aliquota_ad_valorem_id WHERE v.tributo_id = 1`, func(rw pgx.Rows) error {
			var x isProduto
			err := rw.Scan(&x.ID, &x.NCM, &x.Ini, &x.Fim)
			r.isProdutos = append(r.isProdutos, x)
			return err
		}},
		{`SELECT aliquota_ad_valorem_produto_id, ncm_codigo, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_excecao_ad_valorem_produto`, func(rw pgx.Rows) error {
			var x isExcecao
			err := rw.Scan(&x.ProdutoID, &x.NCM, &x.Ini, &x.Fim)
			r.isExcecoes = append(r.isExcecoes, x)
			return err
		}},
		{`SELECT p.id, p.ncm_codigo, ` + vg("p.inicio_vigencia", "p.fim_vigencia") + ` FROM rtc_aliquota_ad_rem_produto p JOIN rtc_aliquota_ad_rem a ON a.id = p.aliquota_ad_rem_id WHERE a.tributo_id = 1`, func(rw pgx.Rows) error {
			var x isProduto
			err := rw.Scan(&x.ID, &x.NCM, &x.Ini, &x.Fim)
			r.isAdRem = append(r.isAdRem, x)
			return err
		}},
		{`SELECT aliquota_ad_rem_produto_id, ncm_codigo, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_excecao_ad_rem_produto`, func(rw pgx.Rows) error {
			var x isExcecao
			err := rw.Scan(&x.ProdutoID, &x.NCM, &x.Ini, &x.Fim)
			r.isAdRemExc = append(r.isAdRemExc, x)
			return err
		}},
		{`SELECT s.id, s.nbs_codigo, ` + vg("s.inicio_vigencia", "s.fim_vigencia") + ` FROM rtc_aliquota_ad_valorem_servico s JOIN rtc_aliquota_ad_valorem v ON v.id = s.aliquota_ad_valorem_id WHERE v.tributo_id = 1`, func(rw pgx.Rows) error {
			var x isProduto
			err := rw.Scan(&x.ID, &x.NCM, &x.Ini, &x.Fim)
			r.isServicos = append(r.isServicos, x)
			return err
		}},
		{`SELECT aliquota_ad_valorem_servico_id, nbs_codigo, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_excecao_ad_valorem_servico`, func(rw pgx.Rows) error {
			var x isExcecao
			err := rw.Scan(&x.ProdutoID, &x.NCM, &x.Ini, &x.Fim)
			r.isServicosExc = append(r.isServicosExc, x)
			return err
		}},
		{`SELECT codigo FROM rtc_ncm`, func(rw pgx.Rows) error {
			var c string
			err := rw.Scan(&c)
			r.ncmExiste[c] = true
			return err
		}},
		{`SELECT codigo FROM rtc_nbs`, func(rw pgx.Rows) error {
			var c string
			err := rw.Scan(&c)
			r.nbsExiste[c] = true
			return err
		}},
		{`SELECT aliquota_ad_valorem_id, nbs_codigo, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_aliquota_ad_valorem_servico`, func(rw pgx.Rows) error {
			var x adVal
			err := rw.Scan(&x.AdValoremID, &x.Codigo, &x.Ini, &x.Fim)
			r.adValoremNBS = append(r.adValoremNBS, x)
			return err
		}},
		{`SELECT fc.classificacao_id, fl.texto_curto, fl.texto, ` + vg("fc.inicio_vigencia", "fc.fim_vigencia") + ` FROM rtc_fundamentacao_classificacao fc JOIN rtc_fundamentacao_legal fl ON fl.id = fc.fundamentacao_id`, func(rw pgx.Rows) error {
			var x fundamento
			err := rw.Scan(&x.ClassID, &x.Curto, &x.Texto, &x.Ini, &x.Fim)
			r.fundamentos = append(r.fundamentos, x)
			return err
		}},
		{`SELECT id, ncm_codigo, classificacao_id, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_ncm_aplicavel`, func(rw pgx.Rows) error {
			var x ncmApl
			err := rw.Scan(&x.ID, &x.NCM, &x.ClassID, &x.Ini, &x.Fim)
			r.ncmAplic = append(r.ncmAplic, x)
			return err
		}},
		{`SELECT ncm_aplicavel_id, ncm_codigo, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_excecao_ncm_aplicavel`, func(rw pgx.Rows) error {
			var x excNCM
			err := rw.Scan(&x.NcmAplID, &x.NCM, &x.Ini, &x.Fim)
			r.excNCM = append(r.excNCM, x)
			return err
		}},
		{`SELECT sigla, codigo FROM rtc_uf`, func(rw pgx.Rows) error {
			var s string
			var c int
			err := rw.Scan(&s, &c)
			r.ufCodigo[s] = c
			return err
		}},
		{`SELECT id, sigla, COALESCE(modelo,0), ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_tipo_dfe ORDER BY id`, func(rw pgx.Rows) error {
			var x TipoDFE
			err := rw.Scan(&x.ID, &x.Sigla, &x.Modelo, &x.Ini, &x.Fim)
			r.TiposDFE = append(r.TiposDFE, x)
			return err
		}},
		{`SELECT classificacao_id, tipo_dfe_id, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_tipo_dfe_classificacao`, func(rw pgx.Rows) error {
			var v vinculo
			err := rw.Scan(&v.A, &v.B, &v.Ini, &v.Fim)
			r.tipoDFEClass = append(r.tipoDFEClass, v)
			return err
		}},
		{`SELECT id, codigo, coalesce(tipo_operacao,''), coalesce(local_incidencia,''), ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_indicador_operacao`, func(rw pgx.Rows) error {
			var x indicador
			err := rw.Scan(&x.ID, &x.Codigo, &x.Tipo, &x.Local, &x.Ini, &x.Fim)
			r.indicadores = append(r.indicadores, x)
			return err
		}},
		{`SELECT lista_servico_codigo, nbs_codigo, indicador_operacao_id, classificacao_id, ps_onerosa, adq_exterior, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_classif_nbs_indop_lc`, func(rw pgx.Rows) error {
			var x nbsClassif
			err := rw.Scan(&x.Lista, &x.NBS, &x.IndOpID, &x.ClassID, &x.PsOnerosa, &x.AdqExterior, &x.Ini, &x.Fim)
			r.nbsClass = append(r.nbsClass, x)
			return err
		}},
	}
	for _, p := range passos {
		if err := varre(ctx, q, p.sql, p.f); err != nil {
			return nil, err
		}
	}
	if err := r.carregarSimples(ctx, q); err != nil {
		return nil, err
	}
	if len(r.Classificacoes) == 0 {
		return nil, fmt.Errorf("tabelas rtc_* vazias: rode as migrations 0118–0121")
	}
	return r, nil
}

// Cache guarda a Referencia carregada uma vez por processo (as tabelas rtc_* só mudam por migration, que reinicia o processo).
type Cache struct {
	mu  sync.Mutex
	ref *Referencia
}

// Obter devolve a Referencia, carregando-a na primeira chamada.
func (c *Cache) Obter(ctx context.Context, q Consultador) (*Referencia, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ref != nil {
		return c.ref, nil
	}
	r, err := Carregar(ctx, q)
	if err != nil {
		return nil, err
	}
	c.ref = r
	return r, nil
}
