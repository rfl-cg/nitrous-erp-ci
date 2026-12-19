package arqtest

import (
	"go/ast"
	"path/filepath"
	"strings"
	"testing"
)

// txIgnorada devolve «arquivo:linha: msg» para cada `_ = x.db.Tx(...)` de f que não está liberado por `//tx:ok motivo` (ROB-63).
// Jogar fora o erro de uma transação some com a gravação perdida: a reserva de envio de uma nota que não se solta, a trilha de
// auditoria que não grava. Quem não pode devolver o erro ao usuário usa db.TxRegistrando (registra no Sentry e no log, e o chamador ainda
// decide); quem ignora de propósito (marca de melhor esforço) escreve o motivo. Só a Tx (a do tenant): AppTx e SysTx têm outros usos.
func txIgnorada(f Fonte) []string {
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			return true
		}
		if id, ok := a.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
			return true
		}
		c, ok := a.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Tx" || !terminaEmDB(sel.X) {
			return true
		}
		if !Liberada(f, a.Pos(), "tx:ok") {
			achados = append(achados, Achado(f, a.Pos(), "o erro de db.Tx foi jogado fora com `_ =`: use db.TxRegistrando, trate o erro ou escreva `//tx:ok motivo` (ROB-63)"))
		}
		return true
	})
	return achados
}

// terminaEmDB diz se a expressão é `db` ou `<algo>.db` (s.db, m.s.db).
func terminaEmDB(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "db"
	case *ast.SelectorExpr:
		return x.Sel.Name == "db"
	}
	return false
}

func TestGuardaTxIgnoradaReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"s.db.Tx ignorado", "package x\nfunc f(s S) {\n\t_ = s.db.Tx(ctx, func(tx T) error { return nil })\n}\n", 1},
		{"m.s.db.Tx ignorado", "package x\nfunc f(m M) {\n\t_ = m.s.db.Tx(ctx, func(tx T) error { return nil })\n}\n", 1},
		{"db.Tx ignorado", "package x\nfunc f(db D) {\n\t_ = db.Tx(ctx, fn)\n}\n", 1},
		{"erro tratado", "package x\nfunc f(s S) error {\n\terr := s.db.Tx(ctx, fn)\n\treturn err\n}\n", 0},
		{"devolvido", "package x\nfunc f(s S) error {\n\treturn s.db.Tx(ctx, fn)\n}\n", 0},
		{"TxRegistrando ignorado já registrou", "package x\nfunc f(s S) {\n\t_ = s.db.TxRegistrando(ctx, \"a.b\", fn)\n}\n", 0},
		{"liberado com motivo (linha de cima)", "package x\nfunc f(s S) {\n\t//tx:ok marca de melhor esforço\n\t_ = s.db.Tx(ctx, fn)\n}\n", 0},
		{"liberado com motivo (mesma linha)", "package x\nfunc f(s S) {\n\t_ = s.db.Tx(ctx, fn) //tx:ok marca de melhor esforço\n}\n", 0},
		{"liberado sem motivo", "package x\nfunc f(s S) {\n\t//tx:ok\n\t_ = s.db.Tx(ctx, fn)\n}\n", 1},
		{"outro método", "package x\nfunc f(s S) {\n\t_ = s.db.SysTx(ctx, fn)\n\t_ = s.cache.Tx(ctx, fn)\n}\n", 0},
		{"só em comentário ou texto", "package x\n// _ = s.db.Tx(ctx, fn)\nvar s = \"_ = s.db.Tx(ctx, fn)\"\n", 0},
		{"dentro de closure", "package x\nfunc f(s S) {\n\tgo func() {\n\t\t_ = s.db.Tx(ctx, fn)\n\t}()\n}\n", 1},
	}
	for _, c := range casos {
		if got := txIgnorada(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// enfeite é o motivo dos `_ = s.db.Tx(` que ficam: marcas e contagens de melhor esforço (consultado_em, última sincronização, contagem
// de anúncios, avisos), cuja falha não muda o resultado nem some com dado de negócio (decisão do lote 34). O que solta uma trava ou grava
// auditoria usa db.TxRegistrando. Cada teto abaixo é a contagem exata de hoje: um `_ = db.Tx(` novo reprova até virar TxRegistrando,
// erro tratado ou `//tx:ok motivo`; ao corrigir um, baixe o teto (a exceção não fica velha).
const enfeite = "marca ou contagem de melhor esforço (decisão do lote 34): a falha não muda o resultado; se virar dado de negócio, trocar por db.TxRegistrando"

// txIgnoradaTeto lista o teto de `_ = db.Tx(` sem marcador por arquivo (ROB-63; molde do teto do ROB-51).
var txIgnoradaTeto = map[string]Excecao{
	"assistente/assistente.go":         {N: 3, Motivo: enfeite},
	"canais/pedidos.go":                {N: 3, Motivo: enfeite},
	"canais/pedidos_import.go":         {N: 4, Motivo: enfeite},
	"canais/perguntas.go":              {N: 1, Motivo: enfeite},
	"canais/publicar.go":               {N: 1, Motivo: enfeite},
	"concorrentes/leitura.go":          {N: 1, Motivo: enfeite},
	"contabilidade/pacote_download.go": {N: 1, Motivo: enfeite},
	"conversa/comandos.go":             {N: 1, Motivo: enfeite},
	"conversa/modulos.go":              {N: 2, Motivo: enfeite},
	"conversa/passos.go":               {N: 1, Motivo: enfeite},
	"conversa/service.go":              {N: 2, Motivo: enfeite},
	"entregas/entregas.go":             {N: 1, Motivo: enfeite},
	"entregas/rua.go":                  {N: 3, Motivo: enfeite},
	"financeiro/bancoapi_aviso.go":     {N: 2, Motivo: enfeite},
	"financeiro/bancoapi_extrato.go":   {N: 1, Motivo: enfeite},
	"financeiro/mp.go":                 {N: 2, Motivo: enfeite},
	"iam/grupo_ia.go":                  {N: 1, Motivo: enfeite},
	"iam/whatsapp_admin_service.go":    {N: 2, Motivo: enfeite},
	"iaresumo/iaresumo.go":             {N: 1, Motivo: enfeite},
	"integracoes/conexao.go":           {N: 3, Motivo: enfeite},
	"platform/mensageria/envio.go":     {N: 1, Motivo: enfeite},
	"vendas/envio_mensagens.go":        {N: 1, Motivo: enfeite},
	"vendas/envios.go":                 {N: 2, Motivo: enfeite},
	"vendas/nota_servico.go":           {N: 1, Motivo: enfeite},
}

// TestArquiteturaNinguemIgnoraOErroDeDbTx percorre api/internal (menos testes, arquivos `*fake*` e a própria platform/db).
func TestArquiteturaNinguemIgnoraOErroDeDbTx(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		if strings.Contains(filepath.Base(f.Rel), "fake") || strings.HasPrefix(f.Rel, "platform/db/") {
			continue
		}
		for _, a := range txIgnorada(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], a)
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, txIgnoradaTeto) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}
