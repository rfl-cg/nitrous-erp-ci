package registros

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/planilha"
)

// As consultas do console, entre empresas. NÃO conferem quem chama: só o pacote plataforma as chama, depois de conferir o dono.

// ConsoleListar é a lista do dono.
func (s *Service) ConsoleListar(ctx context.Context, f FiltroRegistros) (PaginaRegistros, error) {
	c, err := s.conferir(f, true)
	if err != nil {
		return PaginaRegistros{}, err
	}
	out, linhas, err := s.pagina(ctx, porta{console: true}, c)
	if err != nil {
		return out, err
	}
	out.Items, err = s.doConsole(ctx, linhas)
	return out, err
}

// doConsole põe o nome das empresas e o rótulo curto de quem agiu.
func (s *Service) doConsole(ctx context.Context, linhas []linha) ([]RegistroCentral, error) {
	var ids []uuid.UUID
	for _, l := range linhas {
		if l.empresa != nil {
			ids = append(ids, *l.empresa)
		}
	}
	nomes := map[uuid.UUID]string{}
	if len(ids) > 0 {
		err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id, nome FROM app_console_tenants() WHERE id = ANY($1)`, ids)
			if err != nil {
				return err
			}
			var id uuid.UUID
			var nome string
			_, err = pgx.ForEachRow(rows, []any{&id, &nome}, func() error { nomes[id] = nome; return nil })
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	out := make([]RegistroCentral, 0, len(linhas))
	for _, l := range linhas {
		r := registro(l)
		if l.empresa != nil {
			r.EmpresaNome = nomes[*l.empresa]
		}
		if l.atorTipo == "usuario" {
			r.Usuario = rotuloAtor(l.atorTipo, l.atorSufixo)
		} else {
			r.Agente = rotuloAtor(l.atorTipo, l.atorSufixo)
		}
		out = append(out, r)
	}
	return out, nil
}

// ConsoleResumo conta por hora (período de até 48 horas) ou por dia, por gravidade, e os erros por área.
func (s *Service) ConsoleResumo(ctx context.Context, f FiltroRegistros) (ResumoRegistros, error) {
	f.Cursor, f.Page = "", 1
	c, err := s.conferir(f, true)
	if err != nil {
		return ResumoRegistros{}, err
	}
	out := ResumoRegistros{De: c.de, Ate: c.ate, Intervalo: "dia", Pontos: []PontoRegistros{}, ErrosPorArea: []AreaRegistros{}, Fontes: []FonteRegistros{}}
	balde := "day"
	if c.ate.Sub(c.de) <= 48*time.Hour {
		out.Intervalo, balde = "hora", "hour"
	}
	// todos os intervalos do período, mesmo os vazios
	t := c.de.In(br.Fuso)
	t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, br.Fuso)
	if balde == "day" {
		t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, br.Fuso)
	}
	pos := map[int64]int{}
	for t.Before(c.ate) {
		pos[t.Unix()] = len(out.Pontos)
		out.Pontos = append(out.Pontos, PontoRegistros{Inicio: t})
		if balde == "hour" {
			t = t.Add(time.Hour)
		} else {
			t = t.AddDate(0, 0, 1)
		}
	}
	areas, erros := map[string]bool{}, map[string]int{}
	a := porta{console: true}
	prazo, cancel := s.comPrazo(ctx)
	defer cancel()
	for _, fonte := range c.fontes {
		var n []contagem
		err := s.emFonte(prazo, a, func(tx pgx.Tx) (e error) { n, e = contar(ctx, tx, a, fonte, c.base, balde, 0); return e })
		if err != nil {
			marca, fatal := falhaDaFonte(ctx, fonte, err)
			if fatal != nil {
				return out, fatal
			}
			out.Fontes = append(out.Fontes, marca)
			continue
		}
		out.Fontes = append(out.Fontes, FonteRegistros{Fonte: fonte, Disponivel: true})
		for _, x := range n {
			if x.balde == nil || x.gravidade == nil || x.area == nil {
				continue
			}
			out.Total += x.total
			areas[*x.area] = true
			b := *x.balde // hora de parede de Brasília, sem fuso
			i, ok := pos[time.Date(b.Year(), b.Month(), b.Day(), b.Hour(), 0, 0, 0, br.Fuso).Unix()]
			switch *x.gravidade {
			case "erro":
				out.Erros += x.total
				erros[*x.area] += x.total
				if ok {
					out.Pontos[i].Erro += x.total
				}
			case "aviso":
				out.Avisos += x.total
				if ok {
					out.Pontos[i].Aviso += x.total
				}
			default:
				if ok {
					out.Pontos[i].Info += x.total
				}
			}
		}
	}
	if c.tecnicos {
		out.Fontes = append(out.Fontes, FonteRegistros{Fonte: "tecnicos", Motivo: motivoTecnicos})
	}
	out.Areas = len(areas)
	for area, n := range erros {
		out.ErrosPorArea = append(out.ErrosPorArea, AreaRegistros{Area: area, Nome: nomesArea[area], Total: n})
	}
	slices.SortFunc(out.ErrosPorArea, func(a, b AreaRegistros) int {
		if a.Total != b.Total {
			return b.Total - a.Total
		}
		return strings.Compare(a.Area, b.Area)
	})
	return out, nil
}

var reOperacao = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,80}$`)

// ConsoleOperacao é o caminho de uma operação: o que foi gravado com o código dela, os eventos publicados, as entregas de cada
// evento (cada uma com o próprio código) e o que os consumidores gravaram com esses códigos. Aberto pelo código de uma entrega,
// volta também à operação que publicou o evento. «empresa» separa operações de empresas diferentes que usaram o mesmo código.
// Do primeiro passo em diante, até 200.
func (s *Service) ConsoleOperacao(ctx context.Context, operacao, empresa string) (CaminhoOperacao, error) {
	out := CaminhoOperacao{Operacao: operacao, Passos: []PassoOperacao{}, Fontes: []FonteRegistros{}}
	if !reOperacao.MatchString(operacao) {
		return out, apperr.NotFound("Operação")
	}
	base := map[string]any{"areas": areaDe, "ordem": "asc"}
	if empresa != "" {
		id, err := uuid.Parse(empresa)
		if err != nil {
			return out, apperr.NotFound("Operação")
		}
		base["empresa"] = id.String()
	}
	prazo, cancel := s.comPrazo(ctx)
	defer cancel()
	a := porta{console: true}
	type id struct {
		fonte, acao string
		id          uuid.UUID
	}
	vistos := map[id]bool{}
	origem := map[string]string{} // código da entrega -> código de quem publicou o evento
	marcadas := map[string]bool{}
	var linhas []linha
	buscar := func(fonte, chave string, codigos []string) ([]linha, error) {
		var ls []linha
		err := s.emFonte(prazo, a, func(tx pgx.Tx) (e error) {
			filtro := maps.Clone(base)
			filtro[chave] = codigos
			ls, e = ler(ctx, tx, a, fonte, filtro, passosMax+1)
			return e
		})
		if err != nil {
			marca, fatal := falhaDaFonte(ctx, fonte, err)
			if fatal != nil {
				return nil, fatal
			}
			if !marcadas[fonte] {
				marcadas[fonte] = true
				out.Fontes = append(out.Fontes, marca)
			}
		}
		return ls, nil
	}
	guardar := func(ls []linha) {
		for _, l := range ls {
			k := id{l.fonte, l.acao, l.id}
			if !vistos[k] {
				vistos[k] = true
				linhas = append(linhas, l)
			}
		}
	}
	codigos := []string{operacao}
	feitos := map[string]bool{operacao: true}
	proximo := func(proximos []string, codigo string) []string {
		if codigo == "" || feitos[codigo] {
			return proximos
		}
		feitos[codigo] = true
		return append(proximos, codigo)
	}
	// até seis saltos entre operações; cada busca é limitada por fonte, e o prazo do pedido limita o total
	for rodada := 0; rodada < 6 && len(codigos) > 0; rodada++ {
		var proximos []string
		for _, f := range []string{"alteracoes", "console", "eventos"} {
			ls, err := buscar(f, "operacoes", codigos)
			if err != nil {
				return out, err
			}
			guardar(ls)
		}
		// as entregas entram pelas duas pontas: pela origem (o que o evento provocou) e pelo próprio código (de onde veio)
		for _, chave := range []string{"origens", "operacoes"} {
			entregas, err := buscar("entregas", chave, codigos)
			if err != nil {
				return out, err
			}
			guardar(entregas)
			for _, e := range entregas {
				if e.operacao != "" && e.origem != "" {
					origem[e.operacao] = e.origem
				}
				proximos = proximo(proximo(proximos, e.operacao), e.origem)
			}
		}
		codigos = proximos
	}
	if len(linhas) == 0 && len(out.Fontes) == 0 {
		return out, apperr.NotFound("Operação")
	}
	slices.SortFunc(linhas, func(a, b linha) int { return maisRecente(b, a) })
	if len(linhas) > passosMax {
		linhas, out.Cortado = linhas[:passosMax], true
	}
	itens, err := s.doConsole(ctx, linhas)
	if err != nil {
		return out, err
	}
	for i, r := range itens {
		o := linhas[i].origem
		if o == "" {
			o = origem[linhas[i].operacao]
		}
		out.Passos = append(out.Passos, PassoOperacao{RegistroCentral: r, OperacaoOrigem: o, DeslocamentoMS: r.Quando.Sub(itens[0].Quando).Milliseconds()})
	}
	return out, nil
}

// Exportacao é o arquivo da lista do console.
type Exportacao struct {
	Nome    string
	Dados   []byte
	Linhas  int
	Cortado bool
}

var nomesGravidade = map[string]string{"erro": "Erro", "aviso": "Aviso", "info": "Informação"}

// ConsoleExportar gera o CSV dos registros do filtro (até 10.000 linhas; a última linha avisa quando houve corte).
func (s *Service) ConsoleExportar(ctx context.Context, f FiltroRegistros) (Exportacao, error) {
	f.Cursor, f.Page = "", 1
	c, err := s.conferir(f, true)
	if err != nil {
		return Exportacao{}, err
	}
	prazo, cancel := s.comPrazo(ctx)
	defer cancel()
	linhas, fontes, err := s.juntar(ctx, prazo, porta{console: true}, c, exportarMax+1)
	if err != nil {
		return Exportacao{}, err
	}
	out := Exportacao{Nome: "registros-" + c.de.In(br.Fuso).Format(br.LayoutData) + ".csv"}
	truncado := len(linhas) > exportarMax
	if truncado {
		linhas, out.Cortado = linhas[:exportarMax], true
	}
	itens, err := s.doConsole(ctx, linhas)
	if err != nil {
		return out, err
	}
	out.Linhas = len(itens)
	var b strings.Builder
	w := planilha.NovoCSV(&b)
	texto := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return id.String()
	}
	_ = w.Linha([]string{"Data e hora", "Gravidade", "Área", "Ação", "Código da ação", "Empresa", "Quem", "Canal", "Objeto", "Resultado", "Código do erro", "Código da operação"})
	for _, r := range itens {
		quem := r.Usuario
		if quem == "" {
			quem = r.Agente
		}
		_ = w.Linha([]string{br.DataHoraBREm(r.Quando), nomesGravidade[r.Gravidade], r.AreaNome, r.Rotulo, r.Acao,
			r.EmpresaNome, quem, r.Canal, texto(r.Objeto), r.Resultado, r.CodigoErro, r.Operacao})
	}
	for _, x := range fontes {
		if !x.Disponivel && x.Fonte != "tecnicos" {
			_ = w.Linha([]string{"Atenção: a fonte " + x.Fonte + " não respondeu e não foi incluída."})
			out.Cortado = true
		}
	}
	if truncado {
		_ = w.Linha([]string{"Atenção: o arquivo foi cortado em 10.000 registros. Reduza o período ou use os filtros."})
	}
	if err := w.Fechar(); err != nil {
		return out, err
	}
	out.Dados = []byte(b.String())
	return out, nil
}
