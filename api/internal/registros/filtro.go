package registros

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/rotuloslog"
)

// Tetos da consulta.
const (
	PeriodoMaximo = 31 * 24 * time.Hour
	porPaginaMax  = 100
	janelaMax     = 5000 // page*per_page
	totalMax      = 5001
	exportarMax   = 10000
	passosMax     = 200
)

// FiltroRegistros é a entrada das consultas (HTTP e MCP). De e Ate aceitam AAAA-MM-DD (dia de Brasília; Ate inclui o dia) ou um instante
// RFC 3339 (Ate exclusivo). Empresa só vale no console.
type FiltroRegistros struct {
	De, Ate, Area, Empresa, Tipo, Gravidade, Codigo, Q, Cursor string
	Page, PerPage                                              int
}

type cursor struct {
	em    time.Time
	fonte string
	id    uuid.UUID
}

func (c cursor) texto() string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(c.em.UnixMicro(), 10) + "|" + c.fonte + "|" + c.id.String()))
}

func lerCursor(s string) (cursor, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return cursor{}, false
	}
	p := strings.Split(string(b), "|")
	if len(p) != 3 {
		return cursor{}, false
	}
	us, err := strconv.ParseInt(p[0], 10, 64)
	id, err2 := uuid.Parse(p[2])
	return cursor{em: time.UnixMicro(us).UTC(), fonte: p[1], id: id}, err == nil && err2 == nil
}

// consulta é o filtro já conferido.
type consulta struct {
	de, ate   time.Time
	ateDado   bool // sem «ate» do pedido não há limite superior no banco (o relógio do banco é o mesmo, mas não idêntico)
	fontes    []string
	tecnicos  bool
	base      map[string]any // o jsonb das funções, sem o cursor
	cursor    *cursor
	jan       db.Janela
	gravidade string
}

var (
	fontesEmpresa = []string{"alteracoes", "acessos", "integracoes", "banco", "notas"}
	fontesConsole = []string{"alteracoes", "acessos", "integracoes", "banco", "notas", "console"}
	fontesDoTipo  = map[string][]string{"alteracoes": {"alteracoes"}, "acessos": {"acessos"}, "integracoes": {"integracoes", "banco", "notas"}, "console": {"console"}}
	reCodigo      = regexp.MustCompile(`^[A-Za-z0-9_.:/{} -]{1,100}$`)
)

func (s *Service) conferir(f FiltroRegistros, console bool) (consulta, error) {
	c := consulta{base: map[string]any{"areas": areaDe}}
	erros := apperr.Fields{}
	instante := func(campo, v string, fimDoDia bool) time.Time {
		if t, ok := br.DataISOEm(v, br.Fuso); ok {
			if fimDoDia {
				return t.AddDate(0, 0, 1)
			}
			return t
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			erros.Add(campo, "Informe a data como AAAA-MM-DD ou um instante RFC 3339.")
		}
		return t
	}
	agora := s.Now()
	c.ate = agora
	if f.Ate != "" {
		c.ate, c.ateDado = instante("ate", f.Ate, true), true
	}
	c.de = c.ate.Add(-24 * time.Hour)
	if f.De != "" {
		c.de = instante("de", f.De, false)
	}
	if len(erros) == 0 {
		switch {
		case !c.ate.After(c.de):
			erros.Add("ate", "A data final deve ser igual ou posterior à inicial.")
		case c.ate.Sub(c.de) > PeriodoMaximo:
			erros.Add("de", "O período máximo é de 31 dias.")
		}
	}
	c.base["de"] = c.de.UTC().Format(time.RFC3339Nano)
	if c.ateDado {
		c.base["ate"] = c.ate.UTC().Format(time.RFC3339Nano)
	}
	c.fontes = fontesEmpresa
	if console {
		c.fontes = fontesConsole
	}
	c.tecnicos = f.Tipo == "" || f.Tipo == "tecnicos"
	switch {
	case f.Tipo == "":
	case f.Tipo == "tecnicos":
		c.fontes = nil
	case f.Tipo == "console" && !console:
		erros.Add("tipo", "Tipo inválido.")
	case fontesDoTipo[f.Tipo] == nil:
		erros.Add("tipo", "Tipo inválido.")
	default:
		c.fontes = fontesDoTipo[f.Tipo]
	}
	if f.Area != "" {
		if nomesArea[f.Area] == "" {
			erros.Add("area", "Área inválida.")
		}
		c.base["area"] = f.Area
	}
	if f.Gravidade != "" {
		if f.Gravidade != "erro" && f.Gravidade != "aviso" && f.Gravidade != "info" {
			erros.Add("gravidade", "Gravidade inválida.")
		}
		c.base["gravidade"], c.gravidade = f.Gravidade, f.Gravidade
	}
	if console && f.Empresa != "" {
		id, err := uuid.Parse(f.Empresa)
		if err != nil {
			erros.Add("empresa", "Empresa inválida.")
		}
		c.base["empresa"] = id.String()
	}
	if v := strings.TrimSpace(f.Codigo); v != "" {
		if !reCodigo.MatchString(v) {
			erros.Add("codigo", "Informe o código da operação, o identificador do objeto ou o código da ação.")
		}
		c.base["codigo"] = v
		if id, err := uuid.Parse(v); err == nil {
			c.base["codigo_id"] = id.String()
		}
	}
	if v := strings.TrimSpace(f.Q); v != "" {
		if len([]rune(v)) > 100 {
			erros.Add("q", "A busca aceita até 100 caracteres.")
		}
		n := busca.Norm(v)
		objetos, pares, genericas := rotuloslog.Procurar(func(nome string) bool { return strings.Contains(busca.Norm(nome), n) })
		c.base["q"], c.base["q_padrao"] = strings.ToLower(v), busca.Contem(n)
		// listas vazias, nunca nulas: o banco lê cada uma como lista
		c.base["q_objetos"], c.base["q_pares"], c.base["q_acoes"] = append([]string{}, objetos...), append([]string{}, pares...), append([]string{}, genericas...)
	}
	c.jan = db.NovaJanela(f.Page, f.PerPage, 50, porPaginaMax)
	if f.Cursor != "" {
		cur, ok := lerCursor(f.Cursor)
		if !ok {
			erros.Add("cursor", "Cursor inválido.")
		}
		c.cursor, c.jan.Page = &cur, 1
	}
	if c.jan.Page > janelaMax/c.jan.Per {
		erros.Add("page", "A consulta mostra até 5.000 registros. Reduza o período ou use os filtros.")
	}
	return c, erros.Err()
}

// daFonte é o filtro de uma fonte, com o cursor posto em relação a ela.
func (c consulta) daFonte(fonte string) map[string]any {
	if c.cursor == nil {
		return c.base
	}
	m := make(map[string]any, len(c.base)+3)
	for k, v := range c.base {
		m[k] = v
	}
	rel := "depois"
	switch {
	case fonte < c.cursor.fonte:
		rel = "antes"
	case fonte == c.cursor.fonte:
		rel = "igual"
	}
	m["cur_em"], m["cur_rel"], m["cur_id"] = c.cursor.em.Format(time.RFC3339Nano), rel, c.cursor.id.String()
	return m
}
