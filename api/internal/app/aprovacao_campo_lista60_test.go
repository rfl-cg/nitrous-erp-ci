package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// sobras-60: a lista diz o que houve com a aprovação do pedido de campo. Recusada, vencida ou cancelada só vale enquanto o pedido é o
// mesmo que foi avaliado: editado, aprovado depois ou vendido, deixa de marcar.
func TestListaAprovacaoDoPedidoDeCampo(t *testing.T) {
	h := setup(t)
	type empresa struct {
		x         cenario9
		aprovador *client
	}
	// o pedido de aprovação do campo só se abre com o acesso no modo «ativo»
	montar := func(nome string) empresa {
		x := montar9(t, h, nome)
		x.modo(`{"vendas":"ativo"}`)
		x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"))
		ap, _ := usuarioNoGrupo(t, h, x.k.dono, "Aprovador "+nome, []string{"alcada.aprovar", "alcada.ver"})
		return empresa{x, ap}
	}
	doCampo := func(e empresa) string { // desconto de 10%: só com aprovação
		chave := uuid.NewString()
		r := e.x.vendedor.doCampo(chave, time.Time{}, e.x.pedido("2", "10", map[string]any{"offline_id": chave}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// na lista: «aguarda» quando ainda espera; senão, o motivo (vazio = nada a marcar)
	naLista := func(e empresa, lista, id string) string {
		var out struct {
			Items []struct {
				ID        string `json:"id"`
				Aguarda   bool   `json:"aguardando_aprovacao"`
				Encerrada string `json:"aprovacao_encerrada"`
			} `json:"items"`
		}
		r := e.x.vendedor.do("GET", "/v1/"+lista, nil)
		expect(t, r, 200)
		r.JSON(&out)
		for _, p := range out.Items {
			if p.ID != id {
				continue
			}
			if p.Aguarda {
				return "aguarda" + p.Encerrada
			}
			return p.Encerrada
		}
		return "fora da lista"
	}
	confere := func(e empresa, nome, id, quero string) {
		t.Helper()
		if got := naLista(e, "orcamentos", id); got != quero {
			t.Fatalf("%s: %q, esperava %q", nome, got, quero)
		}
	}
	aberta := func(e empresa, id string) string {
		var ap string
		if err := h.db.Sys.QueryRow(t.Context(), `SELECT id FROM aprovacoes WHERE alvo_id = $1 AND estado = 'pendente'`, id).Scan(&ap); err != nil {
			t.Fatal(err)
		}
		return ap
	}
	recusar := func(e empresa, id string) {
		expect(t, e.aprovador.do("POST", "/v1/aprovacoes/"+aberta(e, id)+"/rejeitar", map[string]any{"motivo": "Desconto alto"}), 200)
	}

	a, b := montar("Aprov Lista 60"), montar("Aprov Lista 60 Outra")

	recusado := doCampo(a)
	confere(a, "esperando", recusado, "aguarda")
	recusar(a, recusado)
	confere(a, "recusado", recusado, "recusada")

	// outra empresa: não vê o pedido nem a recusa; a dela segue esperando
	deFora := doCampo(b)
	confere(b, "da outra empresa", deFora, "aguarda")
	confere(b, "pedido alheio", recusado, "fora da lista")
	confere(a, "pedido alheio", deFora, "fora da lista")

	// editado depois da recusa: o que foi recusado não é mais o pedido
	expect(t, a.x.vendedor.do("PUT", "/v1/orcamentos/"+recusado, a.x.pedido("2", "2", nil)), 200)
	confere(a, "editado", recusado, "")

	// pedido de novo (pelo escritório) e aprovado depois da recusa; vendido, segue sem marca
	depois := doCampo(a)
	recusar(a, depois)
	novo := solicitar(t, a.x.vendedor, "venda", depois)
	confere(a, "pedido de novo", depois, "aguarda")
	expect(t, a.aprovador.do("POST", "/v1/aprovacoes/"+novo+"/aprovar", map[string]any{}), 200)
	confere(a, "aprovado depois", depois, "")
	expect(t, a.x.vendedor.do("POST", "/v1/orcamentos/"+depois+"/gerar-venda", map[string]any{"situacao_id": a.x.k.x.sitVen["Concretizada"]}), 200)
	if got := naLista(a, "vendas", depois); got != "" {
		t.Fatalf("vendido: %q", got)
	}

	// vencida e cancelada
	vencido, cancelado := doCampo(a), doCampo(a)
	h.sysExec(t, `UPDATE aprovacoes SET expira_em = now() - interval '1 minute' WHERE alvo_id = $1`, vencido)
	confere(a, "venceu sem ser lida", vencido, "vencida")
	h.sysExec(t, `UPDATE aprovacoes SET estado = 'expirada' WHERE alvo_id = $1`, vencido)
	confere(a, "vencida", vencido, "vencida")
	h.sysExec(t, `UPDATE aprovacoes SET estado = 'cancelada', decidida_em = now() WHERE alvo_id = $1`, cancelado)
	confere(a, "cancelada", cancelado, "cancelada")
}
