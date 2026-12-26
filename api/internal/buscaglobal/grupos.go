package buscaglobal

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/vendas"
)

// Cadastros e itens: a própria lista já ordena por relevância (código, documento, começo, palavra, trecho, som, parecido).

func pessoas(papel cadastros.Papel) func(*Service, context.Context, consulta) ([]AchadoBuscaGlobal, error) {
	return func(s *Service, ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
		l, _, err := s.cadastros.Listar(ctx, papel, cadastros.Filtro{Q: c.q, PerPage: porGrupo})
		if err != nil {
			return nil, err
		}
		out := make([]AchadoBuscaGlobal, 0, len(l))
		for _, p := range l {
			cidade := p.Cidade
			if p.UF != "" {
				cidade = strings.Trim(cidade+"/"+p.UF, "/")
			}
			out = append(out, AchadoBuscaGlobal{ID: p.ID, Titulo: p.Nome, Codigo: strconv.FormatInt(p.Codigo, 10), Detalhe: cidade, Documento: p.DocumentoFormatado})
		}
		return out, nil
	}
}

func produtos(tipo itens.Tipo) func(*Service, context.Context, consulta) ([]AchadoBuscaGlobal, error) {
	return func(s *Service, ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
		l, _, err := s.itens.Listar(ctx, tipo, itens.Filtro{Q: c.q, PerPage: porGrupo})
		if err != nil {
			return nil, err
		}
		out := make([]AchadoBuscaGlobal, 0, len(l))
		for _, p := range l {
			out = append(out, AchadoBuscaGlobal{ID: p.ID, Titulo: p.Nome, Codigo: p.Codigo, Detalhe: p.GrupoNome, Valor: p.ValorVenda})
		}
		return out, nil
	}
}

// Documentos: a lista vem por data; a relevância aqui escolhe as cinco linhas (número exato, começo, trecho, parecido).

type candidatoBusca struct {
	achado  AchadoBuscaGlobal
	codigos []string // número, código ou chave: casam por inteiro
	nomes   []string // nomes e texto: começo, palavra e trecho
}

// nivel é a relevância de um candidato (menor = melhor): 0 número ou código exato, 1 começa com o texto, 2 uma palavra começa com a
// primeira digitada, 3 contém todas as palavras, 4 só parecido.
func nivel(q string, termos []string, c candidatoBusca) int {
	alvo := busca.Norm(strings.TrimPrefix(q, "#"))
	for _, k := range c.codigos {
		if k != "" && busca.Norm(k) == alvo {
			return 0
		}
	}
	frase := strings.Join(termos, " ")
	tudo := ""
	melhor := 4
	for _, n := range append(append([]string{}, c.nomes...), c.codigos...) {
		n = busca.Norm(n)
		if n == "" {
			continue
		}
		tudo += " " + n
		switch {
		case strings.HasPrefix(n, frase):
			return 1
		case len(termos) > 0 && strings.Contains(" "+n, " "+termos[0]):
			melhor = min(melhor, 2)
		}
	}
	if melhor > 3 && len(termos) > 0 && !slices.ContainsFunc(termos, func(t string) bool { return !strings.Contains(tudo, t) }) {
		return 3
	}
	return melhor
}

// escolher ordena por relevância (empate: a ordem em que vieram), tira repetidos e fica com os cinco primeiros.
func escolher(q string, cs []candidatoBusca) []AchadoBuscaGlobal {
	termos := busca.Termos(strings.TrimPrefix(q, "#"))
	niveis := map[uuid.UUID]int{}
	var unicos []candidatoBusca
	for _, c := range cs {
		if _, ja := niveis[c.achado.ID]; ja {
			continue
		}
		niveis[c.achado.ID] = nivel(q, termos, c)
		unicos = append(unicos, c)
	}
	slices.SortStableFunc(unicos, func(a, b candidatoBusca) int { return niveis[a.achado.ID] - niveis[b.achado.ID] })
	out := make([]AchadoBuscaGlobal, 0, porGrupo)
	for _, c := range unicos[:min(porGrupo, len(unicos))] {
		out = append(out, c.achado)
	}
	return out
}

// diaDe é o dia de Brasília de um instante, como a lista de notas mostra.
func diaDe(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return br.DiaEmBrasilia(t).Format(time.DateOnly)
}

func pedidos(etapa string) func(*Service, context.Context, consulta) ([]AchadoBuscaGlobal, error) {
	return func(s *Service, ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
		var cs []candidatoBusca
		filtros := []vendas.FiltroPedidos{{Q: c.q, PerPage: daLista}}
		if c.numero > 0 { // o documento com este número entra mesmo que os mais novos encham a lista
			filtros = []vendas.FiltroPedidos{{Numero: c.numero, PerPage: daLista}, filtros[0]}
		}
		for _, f := range filtros {
			p, err := s.vendas.Listar(ctx, etapa, f)
			if err != nil {
				return nil, err
			}
			for _, x := range p.Items {
				numero := strconv.FormatInt(x.Numero, 10)
				cs = append(cs, candidatoBusca{
					achado:  AchadoBuscaGlobal{ID: x.ID, Titulo: x.ClienteNome, Codigo: numero, Detalhe: x.Situacao.Nome, Valor: x.Total, Data: x.Data},
					codigos: []string{numero}, nomes: []string{x.ClienteNome, x.ClienteFantasia},
				})
			}
		}
		return escolher(c.q, cs), nil
	}
}

func (s *Service) compras(ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
	var cs []candidatoBusca
	for _, tipo := range []string{subtipoProduto, subtipoServico} {
		p, err := s.estoque.ListarCompras(ctx, tipo, estoque.FiltroCompras{Q: c.q, PerPage: daLista})
		if err != nil {
			return nil, err
		}
		for _, x := range p.Items {
			numero := strconv.FormatInt(x.Numero, 10)
			cs = append(cs, candidatoBusca{
				achado:  AchadoBuscaGlobal{ID: x.ID, Subtipo: tipo, Titulo: x.FornecedorNome, Codigo: numero, Detalhe: x.Situacao.Nome, ValorCusto: x.Total, Data: x.DataEmissao},
				codigos: []string{numero, x.NFeNumero}, nomes: []string{x.FornecedorNome, x.FornecedorFantasia},
			})
		}
	}
	return escolher(c.q, cs), nil
}

func contas(tipo string) func(*Service, context.Context, consulta) ([]AchadoBuscaGlobal, error) {
	return func(s *Service, ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
		var cs []candidatoBusca
		filtros := []financeiro.FiltroLancamentos{{Q: c.q, PerPage: daLista}}
		if c.numero > 0 {
			filtros = []financeiro.FiltroLancamentos{{Numero: c.numero, PerPage: daLista}, filtros[0]}
		}
		for _, f := range filtros {
			p, err := s.financeiro.Listar(ctx, tipo, f)
			if err != nil {
				return nil, err
			}
			for _, x := range p.Items {
				numero := strconv.FormatInt(x.Numero, 10)
				detalhe := x.EntidadeNome
				if x.SituacaoNome != "" {
					detalhe = strings.TrimPrefix(detalhe+" · "+x.SituacaoNome, " · ")
				}
				cs = append(cs, candidatoBusca{
					achado:  AchadoBuscaGlobal{ID: x.ID, Titulo: x.Descricao, Codigo: numero, Detalhe: detalhe, Valor: x.Valor, Data: x.Vencimento},
					codigos: []string{numero, x.NFe, x.NFSe}, nomes: []string{x.Descricao, x.EntidadeNome, x.EntidadeFantasia},
				})
			}
		}
		return escolher(c.q, cs), nil
	}
}

func (s *Service) notasFiscais(ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
	var cs []candidatoBusca
	for _, m := range []struct {
		modelo  int
		subtipo string
	}{{notas.NFe, subtipoNFe}, {notas.NFCe, subtipoNFCe}} {
		filtros := []notas.FiltroNotas{{Q: c.q, PerPage: daLista}}
		if c.numero > 0 {
			filtros = []notas.FiltroNotas{{Numero: c.numero, PerPage: daLista}, filtros[0]}
		}
		for _, f := range filtros {
			p, err := s.notas.Listar(ctx, m.modelo, f)
			if err != nil {
				return nil, err
			}
			for _, x := range p.Items {
				numero := strconv.FormatInt(x.Numero, 10)
				titulo := x.DestinatarioNome
				if titulo == "" {
					titulo = x.NaturezaNome
				}
				cs = append(cs, candidatoBusca{
					achado: AchadoBuscaGlobal{ID: x.ID, Subtipo: m.subtipo, Titulo: titulo, Codigo: numero, Detalhe: x.NaturezaNome, Valor: x.Total,
						Data: diaDe(x.Emissao)},
					codigos: []string{numero, x.Chave}, nomes: []string{x.DestinatarioNome, x.NaturezaNome},
				})
			}
		}
	}
	return escolher(c.q, cs), nil
}

func (s *Service) notasDeServico(ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
	var cs []candidatoBusca
	filtros := []notasservico.FiltroNotasServico{{Q: c.q, PerPage: daLista}}
	if c.numero > 0 {
		n := strconv.FormatInt(c.numero, 10)
		filtros = []notasservico.FiltroNotasServico{{Numero: n, PerPage: daLista}, {RPS: c.numero, PerPage: daLista}, filtros[0]}
	}
	for _, f := range filtros {
		p, err := s.nfse.Listar(ctx, f)
		if err != nil {
			return nil, err
		}
		for _, x := range p.Items {
			rps := strconv.FormatInt(x.Numero, 10)
			numero := x.NumeroNFSe
			if numero == "" {
				numero = rps
			}
			cs = append(cs, candidatoBusca{
				achado: AchadoBuscaGlobal{ID: x.ID, Titulo: x.TomadorNome, Codigo: numero, Detalhe: x.NaturezaNome, Valor: x.Valor,
					Data: diaDe(x.Emissao)},
				codigos: []string{x.NumeroNFSe, rps, x.Chave}, nomes: []string{x.TomadorNome, x.NaturezaNome},
			})
		}
	}
	return escolher(c.q, cs), nil
}

func (s *Service) funcionarios(ctx context.Context, c consulta) ([]AchadoBuscaGlobal, error) {
	l, _, err := s.cadastros.ListarFuncionarios(ctx, cadastros.Filtro{Q: c.q, PerPage: daLista}, "", "")
	if err != nil {
		return nil, err
	}
	cs := make([]candidatoBusca, 0, len(l))
	for _, f := range l {
		codigo := strconv.FormatInt(f.Codigo, 10)
		cs = append(cs, candidatoBusca{achado: AchadoBuscaGlobal{ID: f.ID, Titulo: f.Nome, Codigo: codigo, Detalhe: f.Grupo}, codigos: []string{codigo}, nomes: []string{f.Nome}})
	}
	return escolher(c.q, cs), nil
}
