package relatorios

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/dourado"
)

// DUP-200: o `$n` montado com len(args) saiu dos relatórios e foi para db.Condicoes (Param, Add, Proximo). testdata/param_dourado.txt é a
// consulta (texto e argumentos) que cada caso mandou ao banco no commit anterior à troca: tem de continuar byte a byte a mesma (regra 11),
// em cada ramo de filtro opcional. Sem banco: dourado.Gravador anota a primeira consulta de cada caso e devolve erro. A data de hoje vira
// «<HOJE>» para o arquivo não envelhecer.

var (
	douradoLojaA = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	douradoLojaB = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	douradoIDX   = "33333333-3333-3333-3333-333333333333"
	douradoIDY   = "44444444-4444-4444-4444-444444444444"
)

// douradoConsultas são as combinações de Consulta que os casos usam: sem filtro, com todas as lojas e filtros de texto/data, e com ids.
func douradoConsultas() map[string]Consulta {
	lojas := []uuid.UUID{douradoLojaA, douradoLojaB}
	return map[string]Consulta{
		"vazio": {OrdemSQL: "nome", Limite: 10},
		"lojas": {OrdemSQL: "nome", Limite: 10, Lojas: lojas, LojasFiltrar: true},
		"texto": {OrdemSQL: "nome", Limite: 10, Lojas: lojas, LojasFiltrar: true, F: map[string]string{
			"de": "2026-03-01", "ate": "2026-03-31", "competencia_de": "2026-01-01", "competencia_ate": "2026-12-31", "nome": "ana", "descricao": "aluguel",
			"valor_de": "10,50", "valor_ate": "999", "situacao": "atrasado", "entidade": "cliente", "mes": "3", "cidade": "Recife", "uf": "PE", "tipo": "cliente",
			"codigo": "ab_1", "situacao_financeira": "atrasado", "classe": "A", "marca": "acme", "modelo": "x1", "agrupar": "venda", "dias": "30",
		}},
		// vendas.CondicoesPedido percorre um mapa: com mais de um destes (cliente, vendedor, centro de custo, canal) a ordem das condições
		// muda a cada rodada. Cada consulta abaixo leva só um deles, para o arquivo dourado ser estável.
		"ids": {OrdemSQL: "nome", Limite: 10, Lojas: lojas, LojasFiltrar: true, F: map[string]string{
			"de": "2026-03-01", "ate": "2026-03-31", "conta_bancaria_id": douradoIDX, "forma_id": douradoIDY, "plano_conta_id": douradoIDX,
			"cliente_id": douradoIDX, "item_id": douradoIDX, "grupo_id": douradoIDY, "fornecedor_id": douradoIDX, "tag_id": douradoIDY,
			"situacao_id": douradoIDX, "numero": "7", "situacao": "rascunho", "tipo": "produto", "classe": "B", "mes": "12",
		}},
		"ids-centro": {OrdemSQL: "nome", Limite: 10, F: map[string]string{
			"ate": "2026-03-31", "plano_conta_id": douradoIDX, "centro_custo_id": douradoIDY, "item_id": douradoIDX, "classe": "C", "mes": "1", "de": "2026-01-01",
		}},
		"ids-canal": {OrdemSQL: "nome", Limite: 10, Lojas: lojas, LojasFiltrar: true, F: map[string]string{"canal_id": douradoIDY, "situacao_id": douradoIDX, "conta_bancaria_id": douradoIDY, "tipo": "servico"}},
		"ids-sem-loja": {OrdemSQL: "nome", Limite: 10, F: map[string]string{
			"ate": "2026-03-31", "conta_bancaria_id": douradoIDX, "vendedor_id": douradoIDY, "item_id": douradoIDX, "grupo_id": douradoIDY, "classe": "C", "mes": "1", "de": "2026-01-01",
		}},
	}
}

type casoDourado struct {
	nome    string
	periodo bool // relatório de vendas: sem de/ate ele usa o mês atual, e o arquivo envelheceria; o caso põe um período fixo
	roda    func(ctx context.Context, tx *dourado.Gravador, c Consulta) error
}

func douradoRunner(r Runner) func(context.Context, *dourado.Gravador, Consulta) error {
	return func(ctx context.Context, tx *dourado.Gravador, c Consulta) error { _, err := r(ctx, tx, c); return err }
}

func TestParamRelatoriosMesmoSQLDeAntes(t *testing.T) {
	ctx := context.Background()
	casos := []casoDourado{
		{nome: "financeiro/pagar", periodo: false, roda: douradoRunner(rodarFinanceiro(finPagar))},
		{nome: "financeiro/receber", periodo: false, roda: douradoRunner(rodarFinanceiro(finReceber))},
		{nome: "financeiro/extrato", periodo: false, roda: douradoRunner(rodarFinanceiro(finExtrato))},
		{nome: "financeiro/plano", periodo: false, roda: douradoRunner(rodarFinanceiro(finPlano))},
		{nome: "financeiro/centro", periodo: false, roda: douradoRunner(rodarFinanceiro(finCentro))},
		{nome: "bancos", periodo: false, roda: douradoRunner(rodarBancos)},
		{nome: "aniversariantes", periodo: false, roda: douradoRunner(rodarAniversariantes)},
		{nome: "integridade-estoque", periodo: false, roda: douradoRunner(rodarIntegridadeEstoque)},
		{nome: "abc/produtos", periodo: true, roda: douradoRunner(rodarABC(true))},
		{nome: "abc/clientes", periodo: true, roda: douradoRunner(rodarABC(false))},
		{nome: "clientes-mais-compram", periodo: true, roda: douradoRunner(rodarClientesMaisCompram)},
		{nome: "produtos-vendidos", periodo: true, roda: douradoRunner(rodarAgregado(modoProdutos))},
		{nome: "servicos-prestados", periodo: true, roda: douradoRunner(rodarAgregado(modoServicos))},
		{nome: "itens-vendidos", periodo: true, roda: douradoRunner(rodarItensVendidos)},
		{nome: "itens-vendidos/exportar", periodo: true, roda: func(ctx context.Context, tx *dourado.Gravador, c Consulta) error {
			c.Exportar = true
			_, err := rodarItensVendidos(ctx, tx, c)
			return err
		}},
		{nome: "posicao", periodo: false, roda: douradoRunner(rodarPosicao)},
		{nome: "movimentacoes", periodo: false, roda: douradoRunner(rodarMovimentacoes)},
		{nome: "cotacoes", periodo: false, roda: douradoRunner(rodarCotacoes)},
		{nome: "posicao-em", periodo: false, roda: func(ctx context.Context, tx *dourado.Gravador, c Consulta) error {
			fim, _, _ := fimDoDiaPassado("2026-02-10")
			_, err := rodarPosicaoEm(ctx, tx, c, fim)
			return err
		}},
		{nome: "produtos", periodo: false, roda: douradoRunner(itensCadastro(false).Run)},
		{nome: "servicos", periodo: false, roda: douradoRunner(itensCadastro(true).Run)},
		{nome: "carteira", periodo: false, roda: func(ctx context.Context, tx *dourado.Gravador, c Consulta) error {
			_, err := carteira(ctx, tx, c.F, c.Lojas, c.LojasFiltrar)
			return err
		}},
	}
	nomesConsulta := []string{"vazio", "lojas", "texto", "ids", "ids-centro", "ids-canal", "ids-sem-loja"}
	consultas := douradoConsultas()
	var obtido []string
	for _, cs := range casos {
		for _, nc := range nomesConsulta {
			g := &dourado.Gravador{ExisteSempre: true, SemLinhas: true}
			var avisos []string
			func() {
				defer func() {
					if r := recover(); r != nil {
						avisos = append(avisos, fmt.Sprintf("pânico: %v", r))
					}
				}()
				c := consultas[nc]
				if cs.periodo && c.F["de"] == "" && c.F["ate"] == "" {
					c.F = map[string]string{"de": "2026-02-01", "ate": "2026-02-28"}
					for k, v := range consultas[nc].F {
						c.F[k] = v
					}
				}
				_ = cs.roda(ctx, g, c)
			}()
			obtido = append(obtido, semDataDeHoje(g.Linha(cs.nome+"/"+nc, avisos...)))
		}
	}
	for _, p := range []agingParams{
		{lado: "receber", dataBase: "2026-01-10", criterio: "vencimento"},
		{lado: "pagar", dataBase: "2026-01-10", criterio: "emissao", filtrar: true, lojas: []uuid.UUID{douradoLojaA}},
		{lado: "receber", dataBase: "2026-01-10", criterio: "vencimento", pessoa: douradoIDX, plano: douradoIDY, filtrar: true, lojas: []uuid.UUID{douradoLojaA, douradoLojaB}},
		{lado: "receber", dataBase: br.Hoje(), criterio: "emissao", pessoa: douradoIDX},
		{lado: "pagar", dataBase: "2999-01-01", criterio: "vencimento", plano: douradoIDY, filtrar: true},
	} {
		sql, args := agingCTE(p)
		obtido = append(obtido, semDataDeHoje(fmt.Sprintf("aging/%s/%s/%v/%v/%v|%q|%v", p.lado, p.criterio, p.filtrar, p.pessoa != "", p.plano != "", sql, args)))
	}
	vazios := 0
	for _, l := range obtido {
		if strings.HasSuffix(l, "|") || strings.Contains(l, "pânico") {
			vazios++
			t.Logf("sem consulta: %.90s", l)
		}
	}
	t.Logf("%d casos, %d sem consulta", len(obtido), vazios)
	dourado.Confere(t, "testdata/param_dourado.txt", obtido)
}

// semDataDeHoje troca as datas que dependem do relógio (hoje e o «amanhã» do saldo bancário, b.data < amanhã) por marcadores,
// para o dourado não vencer na virada do dia.
func semDataDeHoje(l string) string {
	hoje := br.Hoje()
	if d, err := time.Parse("2006-01-02", hoje); err == nil {
		l = strings.ReplaceAll(l, d.AddDate(0, 0, 1).String(), "<AMANHA>")
	}
	return strings.ReplaceAll(l, hoje, "<HOJE>")
}
