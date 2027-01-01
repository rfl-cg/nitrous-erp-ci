package plataforma

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/github"
	"nitrous/api/internal/platform/texto"
)

// ---------- Tela «Lotes e publicações» (CD-23): onde está cada lote e quais versões foram para o ar ----------
// Só leitura. O quadro dos lotes é um arquivo JSON que a orquestração mantém no repositório (formato em docs/ORQUESTRACAO.md); o
// histórico de publicações a própria API registra em cada subida (lotes_rotina.go). Falha do GitHub mantém o último quadro bom e nunca
// esconde as publicações. O token nunca entra em resposta, log nem erro.

const (
	validadePlacar  = 5 * time.Minute
	novaTentativa   = time.Minute // depois de uma falha; o limite de uso do GitHub quem segura é o cliente
	prazoPlacar     = 10 * time.Second
	prazoTitulos    = 8 * time.Second // teto de todos os títulos de uma página
	tetoPlacar      = 256 << 10       // tamanho do arquivo depois de decodificado
	lotesMaximos    = 200
	pacotesMaximos  = 500
	titulosGuarda   = 500
	validadeSemNome = 10 * time.Minute // versão que o GitHub não soube dizer: só pergunta de novo depois disto
)

var reSHA = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// PlacarLote é um lote do quadro.
type PlacarLote struct {
	Numero         int    `json:"numero"`
	Titulo         string `json:"titulo"`
	Estado         string `json:"estado" enum:"planejado,em_construcao,em_revisao,em_teste,aguardando_publicacao,publicado"`
	PacotesProntos int    `json:"pacotes_prontos"`
	PacotesTotal   int    `json:"pacotes_total"`
	Previsao       string `json:"previsao,omitempty" doc:"Data AAAA-MM-DD"`
	Falta          string `json:"falta,omitempty" doc:"O que falta, em uma frase"`
}

// PlacarLotes é o conteúdo do arquivo, já conferido.
type PlacarLotes struct {
	AtualizadoEm time.Time    `json:"atualizado_em" doc:"Quando a orquestração atualizou o arquivo"`
	Previsao     string       `json:"previsao,omitempty" doc:"Previsão geral, data AAAA-MM-DD"`
	Lotes        []PlacarLote `json:"lotes"`
}

// LotesPainel é o quadro dos lotes e o estado da leitura.
type LotesPainel struct {
	Configurado bool         `json:"configurado"`
	Falta       []string     `json:"falta" doc:"Variáveis do servidor que faltam"`
	Disponivel  bool         `json:"disponivel" doc:"false: a última leitura falhou; o quadro, se houver, é o da última leitura boa"`
	LidoEm      *time.Time   `json:"lido_em,omitempty" doc:"Última leitura boa"`
	Problema    string       `json:"problema,omitempty"`
	TentarApos  *time.Time   `json:"tentar_apos,omitempty" doc:"O GitHub limitou o número de chamadas até esta hora"`
	Placar      *PlacarLotes `json:"placar,omitempty"`
}

// PublicacaoConsole é uma versão que foi para o ar.
type PublicacaoConsole struct {
	Versao         string    `json:"versao"`
	Titulo         string    `json:"titulo,omitempty" doc:"Mensagem da alteração no GitHub; vazio quando o GitHub não informa"`
	Link           string    `json:"link,omitempty"`
	Migration      string    `json:"migration"`
	Ambiente       string    `json:"ambiente"`
	PrimeiraSubida time.Time `json:"primeira_subida"`
	NoAr           bool      `json:"no_ar" doc:"Versão deste servidor agora"`
}

// PaginaPublicacoes é o histórico, do mais novo para o mais antigo.
type PaginaPublicacoes struct {
	Itens  []PublicacaoConsole `json:"itens"`
	Total  int                 `json:"total"`
	Pagina int                 `json:"pagina"`
	PorPag int                 `json:"por_pagina"`
}

type tituloVersao struct {
	titulo, link string
	ate          time.Time // zero = definitivo
}

// memoriaLotes é o que o Service guarda desta tela. Cada leitura tem a própria trava: o quadro lento não segura o histórico.
type memoriaLotes struct {
	uma     sync.Once
	cliente *github.Cliente
	mu      sync.Mutex // quadro
	em      time.Time  // última tentativa
	painel  LotesPainel
	muT     sync.Mutex // títulos
	titulos map[string]tituloVersao
}

func (s *Service) lotesGitHub() *github.Cliente {
	s.lotes.uma.Do(func() {
		s.lotes.cliente = &github.Cliente{Token: s.cfg.GitHubReadToken, Base: s.cfg.GitHubAPIURL, PermitirLocal: s.env != "prod"}
	})
	return s.lotes.cliente
}

// Lotes é o quadro dos lotes, com cache de 5 minutos.
func (s *Service) Lotes(ctx context.Context) (LotesPainel, error) {
	if _, err := s.Dono(ctx); err != nil {
		return LotesPainel{}, err
	}
	falta := []string{}
	if s.cfg.GitHubReadToken == "" {
		falta = append(falta, "NITROUS_GITHUB_READ_TOKEN")
	}
	ramo, caminho, ok := strings.Cut(s.cfg.GitHubPlacar, ":")
	if !ok || ramo == "" || caminho == "" {
		falta = append(falta, "NITROUS_GITHUB_PLACAR")
	}
	if len(falta) > 0 {
		return LotesPainel{Falta: falta}, nil
	}
	m := &s.lotes
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.em.IsZero() && s.Now().Sub(m.em) < validadePlacar {
		return m.painel, nil
	}
	// quem pediu pode desistir: a leitura segue e fica guardada
	c, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoPlacar)
	defer cancela()
	placar, err := s.lerPlacar(c, ramo, caminho)
	agora := s.Now()
	p := LotesPainel{Configurado: true, Falta: falta, Disponivel: err == nil, LidoEm: m.painel.LidoEm, Placar: m.painel.Placar}
	m.em = agora
	if err == nil {
		p.LidoEm, p.Placar = &agora, placar
	} else {
		slog.WarnContext(ctx, "console: quadro dos lotes indisponível", "err", err)
		p.Problema, p.TentarApos = problemaPlacar(err)
		m.em = agora.Add(novaTentativa - validadePlacar)
	}
	m.painel = p
	return p, nil
}

type erroPlacar struct{ motivo string }

func (e *erroPlacar) Error() string { return "placar fora do formato: " + e.motivo }

func problemaPlacar(err error) (string, *time.Time) {
	var formato *erroPlacar
	var limite *github.ErroLimite
	switch {
	case errors.As(err, &formato):
		return "O arquivo do quadro de lotes não está no formato esperado: " + formato.motivo + ".", nil
	case errors.As(err, &limite):
		return "O GitHub limitou o número de chamadas.", &limite.Ate
	case errors.Is(err, github.ErrNaoEncontrado):
		return "O arquivo do quadro de lotes não foi encontrado no repositório. Verifique o endereço configurado e o acesso do token.", nil
	}
	return "Não foi possível consultar o GitHub.", nil
}

func (s *Service) lerPlacar(ctx context.Context, ramo, caminho string) (*PlacarLotes, error) {
	partes := strings.Split(strings.Trim(caminho, "/"), "/")
	for i := range partes {
		partes[i] = url.PathEscape(partes[i])
	}
	var arq struct {
		Tipo        string `json:"type"`
		Codificacao string `json:"encoding"`
		Conteudo    string `json:"content"`
		Tamanho     int    `json:"size"`
	}
	if _, err := s.lotesGitHub().Get(ctx, s.cfg.GitHubRepo, "/contents/"+strings.Join(partes, "/"), url.Values{"ref": {ramo}}, &arq); err != nil {
		return nil, err
	}
	if arq.Tipo != "file" {
		return nil, &erroPlacar{"o endereço não é um arquivo"}
	}
	if arq.Tamanho > tetoPlacar || arq.Codificacao != "base64" {
		return nil, &erroPlacar{"o arquivo passa do tamanho aceito"}
	}
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(arq.Conteudo, "\n", ""))
	if err != nil || len(b) > tetoPlacar {
		return nil, &erroPlacar{"o conteúdo não pôde ser lido"}
	}
	return conferirPlacar(b)
}

var estadosLote = map[string]bool{"planejado": true, "em_construcao": true, "em_revisao": true, "em_teste": true, "aguardando_publicacao": true, "publicado": true}

// conferirPlacar aceita só o formato documentado: campo desconhecido, ausente ou fora do limite recusa o arquivo inteiro (quadro pela
// metade enganaria mais do que quadro nenhum).
func conferirPlacar(b []byte) (*PlacarLotes, error) {
	var a struct {
		AtualizadoEm *time.Time `json:"atualizado_em"`
		Previsao     string     `json:"previsao"`
		Lotes        []struct {
			Numero         *int   `json:"numero"`
			Titulo         string `json:"titulo"`
			Estado         string `json:"estado"`
			PacotesProntos *int   `json:"pacotes_prontos"`
			PacotesTotal   *int   `json:"pacotes_total"`
			Previsao       string `json:"previsao"`
			Falta          string `json:"falta"`
		} `json:"lotes"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil {
		return nil, &erroPlacar{"não é um JSON com os campos esperados"}
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, &erroPlacar{"há conteúdo depois do JSON"}
	}
	if a.AtualizadoEm == nil || a.Lotes == nil {
		return nil, &erroPlacar{"faltam os campos atualizado_em ou lotes"}
	}
	if len(a.Lotes) > lotesMaximos {
		return nil, &erroPlacar{fmt.Sprintf("há mais de %d lotes", lotesMaximos)}
	}
	if !dataValida(a.Previsao) {
		return nil, &erroPlacar{"a previsão geral não é uma data AAAA-MM-DD"}
	}
	out := &PlacarLotes{AtualizadoEm: *a.AtualizadoEm, Previsao: a.Previsao, Lotes: []PlacarLote{}}
	vistos := map[int]bool{}
	for i, l := range a.Lotes {
		ruim := func(motivo string) error { return &erroPlacar{fmt.Sprintf("item %d: %s", i+1, motivo)} }
		titulo := strings.TrimSpace(l.Titulo)
		switch {
		case l.Numero == nil || *l.Numero < 1 || vistos[*l.Numero]:
			return nil, ruim("número ausente, menor que 1 ou repetido")
		case titulo == "" || len([]rune(titulo)) > 200:
			return nil, ruim("título vazio ou com mais de 200 caracteres")
		case !estadosLote[l.Estado]:
			return nil, ruim("estado desconhecido")
		case l.PacotesProntos == nil || l.PacotesTotal == nil || *l.PacotesTotal < 0 || *l.PacotesTotal > pacotesMaximos || *l.PacotesProntos < 0 || *l.PacotesProntos > *l.PacotesTotal:
			return nil, ruim("contagem de pacotes inválida")
		case !dataValida(l.Previsao):
			return nil, ruim("a previsão não é uma data AAAA-MM-DD")
		case len([]rune(l.Falta)) > 300:
			return nil, ruim("o campo falta passa de 300 caracteres")
		}
		vistos[*l.Numero] = true
		out.Lotes = append(out.Lotes, PlacarLote{Numero: *l.Numero, Titulo: titulo, Estado: l.Estado, PacotesProntos: *l.PacotesProntos,
			PacotesTotal: *l.PacotesTotal, Previsao: l.Previsao, Falta: strings.TrimSpace(l.Falta)})
	}
	return out, nil
}

func dataValida(v string) bool {
	if v == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, v)
	return err == nil
}

// Publicacoes é o histórico das versões que foram para o ar.
func (s *Service) Publicacoes(ctx context.Context, pagina, porPagina int) (PaginaPublicacoes, error) {
	if _, err := s.Dono(ctx); err != nil {
		return PaginaPublicacoes{}, err
	}
	jan := db.NovaJanela(pagina, porPagina, 10, 100)
	out := PaginaPublicacoes{Itens: []PublicacaoConsole{}, Pagina: jan.Page, PorPag: jan.Per}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_publicacoes`).Scan(&out.Total); err != nil {
			return err
		}
		limite, args := jan.SQLParam(1)
		rows, err := tx.Query(ctx, `SELECT versao, migration, ambiente, primeira_subida FROM plataforma_publicacoes ORDER BY primeira_subida DESC, versao DESC`+limite, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PublicacaoConsole
			if err := rows.Scan(&p.Versao, &p.Migration, &p.Ambiente, &p.PrimeiraSubida); err != nil {
				return err
			}
			p.NoAr = p.Versao == texto.LimitarAparando(s.versao, 100)
			out.Itens = append(out.Itens, p)
		}
		return rows.Err()
	})
	if err != nil {
		return PaginaPublicacoes{}, err
	}
	s.titular(ctx, out.Itens) // fora da transação: nada de rede com o banco preso
	return out, nil
}

// titular completa cada versão com o título da alteração no GitHub. A versão publicada pode não existir lá (o SHA da imagem nem sempre é
// o da alteração juntada na main): nesse caso a tela mostra só o SHA. Sem token, não consulta.
func (s *Service) titular(ctx context.Context, itens []PublicacaoConsole) {
	if s.cfg.GitHubReadToken == "" {
		return
	}
	c, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoTitulos)
	defer cancela()
	m := &s.lotes
	m.muT.Lock()
	defer m.muT.Unlock()
	if m.titulos == nil || len(m.titulos) > titulosGuarda {
		m.titulos = map[string]tituloVersao{}
	}
	parar := false // limite de uso ou prazo estourado: o resto da página usa só o que já está guardado
	for i := range itens {
		sha := itens[i].Versao
		t, tem := m.titulos[sha]
		if (!tem || (!t.ate.IsZero() && s.Now().After(t.ate))) && !parar && reSHA.MatchString(sha) {
			var commit struct {
				HTMLURL string `json:"html_url"`
				Commit  struct {
					Mensagem string `json:"message"`
				} `json:"commit"`
			}
			_, err := s.lotesGitHub().Get(c, s.cfg.GitHubRepo, "/commits/"+sha, url.Values{"per_page": {"1"}}, &commit) // sem isto a lista de arquivos estoura o teto
			var limite *github.ErroLimite
			switch {
			case errors.As(err, &limite) || c.Err() != nil:
				parar = true
			case err != nil:
				t = tituloVersao{ate: s.Now().Add(validadeSemNome)}
				m.titulos[sha] = t
			default:
				primeira, _, _ := strings.Cut(commit.Commit.Mensagem, "\n")
				t = tituloVersao{titulo: texto.LimitarAparando(primeira, 200)}
				if strings.HasPrefix(commit.HTMLURL, "https://github.com/") {
					t.link = commit.HTMLURL
				}
				m.titulos[sha] = t
			}
		}
		itens[i].Titulo, itens[i].Link = t.titulo, t.link
	}
}
