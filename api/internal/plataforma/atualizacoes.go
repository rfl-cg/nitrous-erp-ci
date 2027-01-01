package plataforma

// CD-24: versões novas e falhas de segurança conhecidas do que o sistema utiliza. A conferência diária (atualizacoes_rotina.go) só roda
// com NITROUS_CONSOLE_VERSOES ligada e envia aos registros públicos apenas o nome e a versão de cada componente. Nada é atualizado daqui:
// «Pedir atualização» abre uma issue.

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

const (
	chaveVersoesRodada = "versoes_rodada" // plataforma_config: a última conferência (JSON); reserva a próxima entre as réplicas
	chaveVersoesFontes = "versoes_fontes" // plataforma_config: estado de cada fonte (JSON)

	porPaginaAtualizacoes = 25
)

var (
	errVersoesDesligadas = apperr.Conflict("A conferência de versões está desativada. Ative a variável NITROUS_CONSOLE_VERSOES no servidor.")
	errAtualizacaoMudou  = apperr.Conflict("A lista de atualizações foi alterada. Recarregue a tela e confira a versão antes de pedir.")
	motivosDeAtualizacao = map[string]string{"seguranca": "correção de falha de segurança", "correcoes": "correções", "recursos": "recursos novos", "maior": "versão maior"}
	riscosDeAtualizacao  = map[string]string{"baixo": "baixo", "medio": "médio", "alto": "alto"}
	ordemDeGravidade     = map[string]int{"": 0, "baixa": 1, "moderada": 2, "alta": 3, "critica": 4}
)

// estadoAtualizacoes é o que o service guarda para esta área (um campo só em Service).
type estadoAtualizacoes struct {
	fontes *FontesDeVersoes // nil = os registros públicos
}

// FontesDeVersoes são os endereços consultados. Os testes trocam por servidores falsos.
type FontesDeVersoes struct {
	ModulosGo string // proxy de módulos do Go
	NPM       string // registro do npm
	Go        string // lista de versões do Go
	Postgres  string // lista de versões do PostgreSQL
	OSV       string // base de falhas conhecidas
}

var fontesPublicas = FontesDeVersoes{
	ModulosGo: "https://proxy.golang.org", NPM: "https://registry.npmjs.org", Go: "https://go.dev/dl/?mode=json",
	Postgres: "https://www.postgresql.org/versions.json", OSV: "https://api.osv.dev",
}

// ComFontesDeVersoes troca os registros públicos (testes).
func (s *Service) ComFontesDeVersoes(f FontesDeVersoes) *Service {
	s.atualizacoes.fontes = &f
	return s
}

// arquivoInventario é gerado no build (scripts/inventario.mjs), AO LADO da pasta do console e nunca dentro dela: tudo o que está lá é
// entregue sem login.
func (s *Service) arquivoInventario() string {
	if s.cfg.Dir == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Clean(s.cfg.Dir)), "inventario.json")
}

// ---------- Leitura ----------

// AtualizacaoComponente é um componente com versão nova ou falha conhecida.
type AtualizacaoComponente struct {
	Ecossistema string     `json:"ecossistema" enum:"go,npm,postgres"`
	Nome        string     `json:"nome"`
	Titulo      string     `json:"titulo"`
	Descricao   string     `json:"descricao"`
	Area        string     `json:"area" enum:"servidor,interface"`
	Atual       string     `json:"atual"`
	Nova        string     `json:"nova" doc:"Vazio = sem versão nova publicada"`
	Motivo      string     `json:"motivo" doc:"seguranca, correcoes, recursos ou maior"`
	Gravidade   string     `json:"gravidade" doc:"baixa, moderada, alta ou critica; vazio = não informada"`
	Risco       string     `json:"risco" doc:"baixo, medio ou alto"`
	Falhas      []string   `json:"falhas" doc:"Identificadores das falhas conhecidas na versão atual"`
	Link        string     `json:"link" doc:"Página das versões do componente"`
	Issue       int        `json:"issue,omitempty" doc:"Issue já aberta para esta versão"`
	IssueLink   string     `json:"issue_link,omitempty" doc:"Endereço da issue no GitHub"`
	ConferidoEm *time.Time `json:"conferido_em,omitempty"`
}

// AtualizacoesResumo são os cartões, sobre todos os componentes (não só a página).
type AtualizacoesResumo struct {
	Total           int        `json:"total" doc:"Componentes acompanhados"`
	EmDia           int        `json:"em_dia" doc:"Sem versão nova e sem falha conhecida, já conferidos"`
	FalhasSeguranca int        `json:"falhas_seguranca" doc:"Componentes com falha conhecida"`
	PiorGravidade   string     `json:"pior_gravidade"`
	Recomendadas    int        `json:"recomendadas" doc:"Só correções, sem falha conhecida"`
	SemUrgencia     int        `json:"sem_urgencia" doc:"Recursos novos e versões maiores, sem falha conhecida"`
	SemComparacao   int        `json:"sem_comparacao" doc:"Bibliotecas em uso numa revisão sem número de versão, sem versão publicada posterior: não contam como em dia"`
	ConferidoEm     *time.Time `json:"conferido_em,omitempty"`

	FalhasSemConferencia int        `json:"falhas_sem_conferencia" doc:"Bibliotecas e linguagem cujas falhas de segurança nunca foram conferidas na versão em uso"`
	FalhasConferidasEm   *time.Time `json:"falhas_conferidas_em,omitempty" doc:"Conferência de falhas mais antiga entre as que valem hoje; ausente = nenhuma"`
}

// FonteDeVersoes é o estado de um dos registros consultados.
type FonteDeVersoes struct {
	Codigo       string     `json:"codigo"`
	Nome         string     `json:"nome"`
	Disponivel   bool       `json:"disponivel"`
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty" doc:"Última consulta completa"`
}

// AtualizacoesPagina é a tela «Atualizações».
type AtualizacoesPagina struct {
	Ativo     bool                    `json:"ativo" doc:"false = NITROUS_CONSOLE_VERSOES desligada"`
	Resumo    AtualizacoesResumo      `json:"resumo"`
	Fontes    []FonteDeVersoes        `json:"fontes"`
	Itens     []AtualizacaoComponente `json:"itens"`
	Total     int                     `json:"total"`
	Pagina    int                     `json:"pagina"`
	PorPagina int                     `json:"por_pagina"`
}

func tituloDoComponente(eco, nome string) (titulo, descricao, link string) {
	switch {
	case eco == "postgres":
		return "PostgreSQL", "Banco de dados", "https://www.postgresql.org/docs/release/"
	case eco == "go" && nome == "stdlib":
		return "Go", "Linguagem do servidor", "https://go.dev/doc/devel/release"
	case eco == "go":
		return nome, "Biblioteca do servidor", "https://pkg.go.dev/" + nome + "?tab=versions"
	}
	return nome, "Biblioteca da interface", "https://www.npmjs.com/package/" + nome + "?activeTab=versions"
}

type linhaVersao struct {
	eco, nome, area, atual, nova, motivo, gravidade, risco string
	falhas                                                 []string
	conferidoEm, falhasEm                                  *time.Time
	issue                                                  *int
	issueVersao                                            string
}

const colunasVersao = `ecossistema, nome, area, atual, nova, motivo, gravidade, risco, falhas, conferido_em, falhas_em, issue, issue_versao`

func lerVersao(r pgx.CollectableRow) (l linhaVersao, err error) {
	err = r.Scan(&l.eco, &l.nome, &l.area, &l.atual, &l.nova, &l.motivo, &l.gravidade, &l.risco, &l.falhas, &l.conferidoEm, &l.falhasEm, &l.issue, &l.issueVersao)
	return l, err
}

func linhasDeVersao(ctx context.Context, tx pgx.Tx) ([]linhaVersao, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasVersao+` FROM plataforma_atualizacoes ORDER BY ecossistema, nome`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, lerVersao)
}

func (l linhaVersao) componente() AtualizacaoComponente {
	c := AtualizacaoComponente{Ecossistema: l.eco, Nome: l.nome, Area: l.area, Atual: l.atual, Nova: l.nova, Motivo: l.motivo,
		Gravidade: l.gravidade, Risco: l.risco, Falhas: l.falhas, ConferidoEm: l.conferidoEm}
	c.Titulo, c.Descricao, c.Link = tituloDoComponente(l.eco, l.nome)
	if c.Falhas == nil {
		c.Falhas = []string{}
	}
	if l.issue != nil && l.issueVersao == l.nova {
		c.Issue = *l.issue
	}
	return c
}

// ordemDeUrgencia põe as falhas primeiro (a mais grave na frente), depois as correções e por último o resto.
func ordemDeUrgencia(a, b AtualizacaoComponente) int {
	peso := func(c AtualizacaoComponente) int {
		switch {
		case len(c.Falhas) > 0:
			return 10 + ordemDeGravidade[c.Gravidade]
		case c.Motivo == "correcoes":
			return 2
		case c.Motivo == "recursos":
			return 1
		}
		return 0
	}
	if d := peso(b) - peso(a); d != 0 {
		return d
	}
	return strings.Compare(strings.ToLower(a.Titulo), strings.ToLower(b.Titulo))
}

// montarAtualizacoes calcula os cartões sobre tudo e devolve a página do filtro. rodada é o instante da última conferência gravada:
// linha que ela não confirmou (fonte sem resposta) não conta como em dia.
func montarAtualizacoes(linhas []linhaVersao, rodada time.Time, filtro string, pagina, porPagina int) AtualizacoesPagina {
	jan := db.NovaJanela(pagina, porPagina, porPaginaAtualizacoes, 100)
	out := AtualizacoesPagina{Ativo: true, Itens: []AtualizacaoComponente{}, Fontes: []FonteDeVersoes{}, Pagina: jan.Page, PorPagina: jan.Per}
	r := &out.Resumo
	var itens []AtualizacaoComponente
	for _, l := range linhas {
		r.Total++
		if l.conferidoEm != nil && (r.ConferidoEm == nil || l.conferidoEm.After(*r.ConferidoEm)) {
			r.ConferidoEm = l.conferidoEm
		}
		if ecossistemaOSV[l.eco] != "" {
			switch {
			case l.falhasEm == nil:
				r.FalhasSemConferencia++
			case r.FalhasConferidasEm == nil || l.falhasEm.Before(*r.FalhasConferidasEm):
				r.FalhasConferidasEm = l.falhasEm
			}
		}
		c := l.componente()
		switch {
		case len(c.Falhas) > 0:
			r.FalhasSeguranca++
			if ordemDeGravidade[c.Gravidade] > ordemDeGravidade[r.PiorGravidade] {
				r.PiorGravidade = c.Gravidade
			}
		case c.Nova == "":
			if confirmadaEm(l.conferidoEm, rodada) && confirmadaEm(l.falhasEm, rodada) {
				// numa pseudoversão não há como saber se existem revisões mais novas
				if l.eco == "go" && rePseudoversao.MatchString(l.atual) {
					r.SemComparacao++
				} else {
					r.EmDia++
				}
			}
			continue
		case c.Motivo == "correcoes":
			r.Recomendadas++
		default:
			r.SemUrgencia++
		}
		if filtro == "" || filtro == c.Area || (filtro == "seguranca" && len(c.Falhas) > 0) {
			itens = append(itens, c)
		}
	}
	slices.SortStableFunc(itens, ordemDeUrgencia)
	out.Total = len(itens)
	ini := min(jan.Offset(), len(itens))
	out.Itens = append(out.Itens, itens[ini:min(ini+jan.Per, len(itens))]...)
	return out
}

// rePseudoversao reconhece «v0.0.0-20240101000000-0123456789ab» e as variantes «v1.2.4-0.…» do Go.
var rePseudoversao = regexp.MustCompile(`[-.]\d{14}-[0-9a-f]{12}(\+incompatible)?$`)

func confirmadaEm(quando *time.Time, rodada time.Time) bool {
	return quando != nil && !quando.Before(rodada)
}

// Atualizacoes é a leitura da tela. Desligada, responde só que está desativada.
func (s *Service) Atualizacoes(ctx context.Context, filtro string, pagina, porPagina int) (AtualizacoesPagina, error) {
	if _, err := s.Dono(ctx); err != nil {
		return AtualizacoesPagina{}, err
	}
	if !s.cfg.Versoes {
		return AtualizacoesPagina{Itens: []AtualizacaoComponente{}, Fontes: []FonteDeVersoes{}, Pagina: 1, PorPagina: porPaginaAtualizacoes}, nil
	}
	var linhas []linhaVersao
	var estados map[string]estadoFonte
	var rodada estadoRodada
	err := s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		if linhas, err = linhasDeVersao(ctx, tx); err != nil {
			return err
		}
		if estados, err = lerEstadoDasFontes(ctx, tx); err != nil {
			return err
		}
		rodada, err = lerRodada(ctx, tx, sqlLerRodada)
		return err
	})
	if err != nil {
		return AtualizacoesPagina{}, err
	}
	out := montarAtualizacoes(linhas, rodada.Gravada, filtro, pagina, porPagina)
	for i := range out.Itens {
		if c := &out.Itens[i]; c.Issue > 0 {
			c.IssueLink = s.urlDaIssue(c.Issue)
		}
	}
	for _, f := range nomesDasFontes {
		if e, ok := estados[f.chave]; ok {
			out.Fontes = append(out.Fontes, FonteDeVersoes{Codigo: f.chave, Nome: f.nome, Disponivel: e.Disponivel, AtualizadoEm: e.AtualizadoEm})
		}
	}
	return out, nil
}

// ---------- Pedir atualização ----------

// PedirAtualizacaoEntrada identifica o componente e a versão que a tela mostrava.
type PedirAtualizacaoEntrada struct {
	Ecossistema string `json:"ecossistema" enum:"go,npm,postgres"`
	Nome        string `json:"nome" minLength:"1" maxLength:"214"`
	Versao      string `json:"versao" minLength:"1" maxLength:"80" doc:"Versão nova mostrada na tela"`
	Motivo      string `json:"motivo" minLength:"10" maxLength:"300"`
}

// PedidoDeAtualizacao é a issue do pedido.
type PedidoDeAtualizacao struct {
	Issue int `json:"issue"`
}

func textoDoPedido(c AtualizacaoComponente) (titulo, corpo string) {
	titulo = "Atualizar " + c.Titulo + " de " + c.Atual + " para " + c.Nova
	linhas := []string{
		"Componente: " + c.Titulo + " (" + strings.ToLower(c.Descricao) + ")",
		"Versão atual: " + c.Atual,
		"Versão nova: " + c.Nova,
		"Motivo: " + motivosDeAtualizacao[c.Motivo],
		"Risco da atualização: " + riscosDeAtualizacao[c.Risco],
	}
	if len(c.Falhas) > 0 {
		linhas = append(linhas, "Falhas conhecidas na versão atual ("+strconv.Itoa(len(c.Falhas))+"): "+strings.Join(c.Falhas, ", "))
	}
	return titulo, strings.Join(linhas, "\n")
}

// PedirAtualizacao abre (uma vez por componente e versão) a issue do pedido e registra a ação na auditoria.
func (s *Service) PedirAtualizacao(ctx context.Context, in PedirAtualizacaoEntrada) (PedidoDeAtualizacao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PedidoDeAtualizacao{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return PedidoDeAtualizacao{}, err
	}
	if !s.cfg.Versoes {
		return PedidoDeAtualizacao{}, errVersoesDesligadas
	}
	var l linhaVersao
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasVersao+` FROM plataforma_atualizacoes WHERE ecossistema = $1 AND nome = $2`, in.Ecossistema, in.Nome)
		if err != nil {
			return err
		}
		l, err = pgx.CollectExactlyOneRow(rows, lerVersao)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && l.nova != in.Versao) {
		return PedidoDeAtualizacao{}, errAtualizacaoMudou
	}
	if err != nil {
		return PedidoDeAtualizacao{}, err
	}
	c := l.componente()
	titulo, corpo := textoDoPedido(c)
	gravar := context.WithoutCancel(ctx) // a issue já existe: a gravação não se perde se a tela desistir
	registrar := func(tx pgx.Tx, numero int) error {
		// só a primeira gravação do número audita: repetir o pedido devolve a mesma issue sem novo registro
		tag, err := tx.Exec(gravar, `UPDATE plataforma_atualizacoes SET issue = $4, issue_versao = $3
			WHERE ecossistema = $1 AND nome = $2 AND (issue IS DISTINCT FROM $4 OR issue_versao <> $3)`, c.Ecossistema, c.Nome, c.Nova, numero)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.auditarTx(gravar, tx, d, Acao{Nome: "atualizacao.pedir", AlvoTipo: "componente", AlvoNome: c.Titulo + " " + c.Nova, Motivo: motivo,
			Dados: map[string]any{"ecossistema": c.Ecossistema, "nome": c.Nome, "versao_atual": c.Atual, "versao_nova": c.Nova, "issue": numero}})
	}
	numero, err := s.abrirIssue(ctx, pedidoDeIssue{origem: "atualizacao", chave: c.Nome + "@" + c.Nova, titulo: titulo, corpo: corpo,
		etiquetas: []string{"dependencies"}, link: "Versões publicadas: " + c.Link, aoSalvar: registrar})
	if err != nil {
		return PedidoDeAtualizacao{}, err
	}
	// issue que já existia não passa por aoSalvar
	err = s.db.SysTx(gravar, func(tx pgx.Tx) error { return registrar(tx, numero) })
	return PedidoDeAtualizacao{Issue: numero}, err
}
