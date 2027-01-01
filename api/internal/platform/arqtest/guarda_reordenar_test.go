package arqtest

import (
	"path/filepath"
	"regexp"
	"testing"
)

// reGravaOrdem casa `UPDATE <tabela> SET ordem = $n` (e `ON CONFLICT … DO UPDATE SET ordem = $n`): a gravação da posição de
// um registro numa lista ordenável.
var reGravaOrdem = regexp.MustCompile(`(?i)UPDATE\s+(\w+\s+){0,2}SET\s+ordem\s*=\s*\$\d`)

// ordemComOutraRegra lista, com a contagem exata, os arquivos que gravam `ordem` sem passar por edicao.Reordenar, porque a
// regra é outra (DUP-176).
var ordemComOutraRegra = map[string]Excecao{
	"financeiro/conciliacao_regras.go": {1, "regras da conciliação: lista sem precondição de versão nem trava consultiva"},
	"rotas/crm.go":                     {1, "paradas da rota de visita: renumeração depois de o serviço inserir, mover ou rolar paradas; a pessoa não envia a coleção nem há versão a conferir"},
	"rotas/rotas.go":                   {1, "ordem das pessoas da rota: UPSERT por (rota, pessoa), não é permutação da coleção"},
	"entregas/rota.go":                 {1, "paradas da entrega: troca por sinal negativo para não violar a unicidade da ordem"},
	"itens/lista.go":                   {1, "fotos do item: ordem dentro de anexos, filtrada por entidade e tipo"},
	"estoque/cotacoes.go":              {1, "itens da cotação: a ordem é regravada junto com o resto da linha"},
}

// TestOrdemDeListaSoPorEdicaoReordenar reprova `UPDATE <tabela> SET ordem = $n` fora de platform/edicao (DUP-176): validar a
// permutação, travar a coleção, conferir a versão e gravar a ordem é um fluxo só, edicao.Reordenar. Os arquivos de
// ordemComOutraRegra seguem outra regra e têm teto exato por arquivo; o que vier a mais, ou a menos, reprova.
func TestOrdemDeListaSoPorEdicaoReordenar(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	for _, f := range Fontes(t, raiz, Opcoes{PularPrefixos: []string{"platform/edicao/"}, SemParse: true}) {
		if n := len(reGravaOrdem.FindAll(f.Texto, -1)); n > 0 {
			achou[f.Rel] = n
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, ordemComOutraRegra) {
		t.Errorf("%s: grava `ordem` com UPDATE próprio; use edicao.Reordenar (DUP-176) ou justifique em ordemComOutraRegra", rel)
	}
}

// TestGuardaDaOrdemPegaCasos prova que a regex reconhece cada forma de gravar a posição e deixa passar o resto.
func TestGuardaDaOrdemPegaCasos(t *testing.T) {
	casos := []struct {
		src  string
		quer int
	}{
		{"UPDATE situacoes_x SET ordem = $2 WHERE id = $1", 1},
		{"update t set ordem=$2 where id=$1", 1},
		{"UPDATE entrega_paradas SET ordem = $2, updated_at = now() WHERE id = $1", 1},
		{"INSERT … ON CONFLICT (a, b) DO UPDATE SET ordem = $3, minutos = $4", 1},
		{"UPDATE anexos x SET ordem = $3 WHERE id = $1", 1},
		{"UPDATE pedido_itens SET ordem = -ordem WHERE pedido_id = $1", 0},
		{"UPDATE compra_itens SET qtd_recebida = $3 WHERE compra_id = $1 AND ordem = $2", 0},
		{"UPDATE frete SET prazo_dias = $12, ordem = $13 WHERE id = $1", 0},
	}
	for _, c := range casos {
		if n := len(reGravaOrdem.FindAllString(c.src, -1)); n != c.quer {
			t.Errorf("%q: achados = %d, queria %d", c.src, n, c.quer)
		}
	}
}
