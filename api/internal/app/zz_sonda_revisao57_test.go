package app_test

// sonda de revisão (descartável): tenta quebrar o cliente do «Ler pedido» da caixa.

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestSondaRev57Cliente(t *testing.T) {
	midiaEsperaCurta(t)
	h, _ := setupCH(t)
	m := montarMsg(t, h, "Sonda", 0)
	h.app.MensageriaFake.Reiniciar()
	c := m.c
	x := montarVendas(t, c)
	inst := instanciaDe(t, h, m.tenant)
	novo := func(nome, celular string) string {
		t.Helper()
		return novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "celular": celular})
	}
	type origem struct{ conv, msg uuid.UUID }
	manda := func(fone, id string) origem {
		t.Helper()
		conv, msg := mandaArquivo(t, h, c, inst, fone, id, midiaPDF)
		return origem{conv, msg.ID}
	}
	aplicar := func(o origem) resp {
		return c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{
			"linhas": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "conversa_id": o.conv, "mensagem_id": o.msg})
	}
	nomes := map[string]string{}
	orcamento := func(r resp) string {
		t.Helper()
		if r.Status != 200 {
			return string(r.Body)
		}
		pid, _ := pedidoVivoDe(r.M())["pedido_id"].(string)
		if pid == "" {
			return "sem orçamento (anotado)"
		}
		var o map[string]any
		c.do("GET", "/v1/orcamentos/"+pid, nil).JSON(&o)
		cli, _ := o["cliente_id"].(string)
		q := ""
		for _, l := range o["itens"].([]any) {
			q += l.(map[string]any)["quantidade"].(string) + " "
		}
		return "orçamento " + pid + " cliente=" + nomes[cli] + " qtd=" + q
	}
	cancela := func() { falarVivo(t, c, "cancela tudo") }

	// S1: o cliente do orçamento é trocado na tela de Orçamentos; o arquivo do primeiro cliente chega de novo
	a := novo("Ana", "(75) 99999-0101")
	b := novo("Bruno", "(75) 99999-0102")
	nomes[a], nomes[b] = "Ana", "Bruno"
	fa := manda("5575999990101", "s1a")
	r := aplicar(fa)
	t.Logf("S1 arquivo da Ana: %d %s", r.Status, orcamento(r))
	pid, _ := pedidoVivoDe(r.M())["pedido_id"].(string)
	var o map[string]any
	c.do("GET", "/v1/orcamentos/"+pid, nil).JSON(&o)
	expect(t, c.do("PUT", "/v1/orcamentos/"+pid, map[string]any{"cliente_id": b, "data": o["data_orcamento"], "condicao": "avista",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "7"}}}), 200)
	r = aplicar(fa)
	t.Logf("S1 depois de trocar para Bruno na tela, arquivo da Ana de novo: %d %s", r.Status, orcamento(r))
	cancela()

	// S2: número desconhecido; depois dois cadastros com o mesmo telefone
	fd := manda("5575999990110", "s2")
	p1 := novo("Dupla Um", "(75) 99999-0110")
	p2 := novo("Dupla Dois", "(75) 99999-0110")
	nomes[p1], nomes[p2] = "Dupla Um", "Dupla Dois"
	det := detalheConversa(t, c, fd.conv)
	r = aplicar(fd)
	t.Logf("S2 sem vínculo (pessoa_id=%v), dois cadastros no mesmo fone: %d %s", det.PessoaID, r.Status, orcamento(r))
	cancela()

	// S2b: cadastro com telefone sem DDD casa com número de outro DDD
	sd := novo("Sem DDD", "99999-0115")
	nomes[sd] = "Sem DDD"
	fx := manda("5511999990115", "s2b")
	det = detalheConversa(t, c, fx.conv)
	r = aplicar(fx)
	t.Logf("S2b DDD 11 x cadastro sem DDD (pessoa_id=%v): %d %s", det.PessoaID, r.Status, orcamento(r))
	cancela()

	// S3: mescla
	o1 := novo("Origem", "(75) 99999-0120")
	d1 := novo("Destino", "(75) 99999-0121")
	nomes[o1], nomes[d1] = "Origem", "Destino"
	fm := manda("5575999990120", "s3")
	expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": d1, "origem_id": o1}), 200)
	r = aplicar(fm)
	t.Logf("S3 depois de mesclar: %d %s", r.Status, orcamento(r))
	cancela()

	// S4: o mesmo usuário toca várias vezes ao mesmo tempo em arquivos de clientes diferentes e de um desconhecido
	fb := manda("5575999990102", "s4b")
	fu := manda("5575999990199", "s4u")
	for rodada := 0; rodada < 6; rodada++ {
		var wg sync.WaitGroup
		origens := []origem{fa, fb, fu, fa, fb, fu}
		st := make([]int, len(origens))
		for i, og := range origens {
			wg.Add(1)
			go func() { defer wg.Done(); st[i] = aplicar(og).Status }()
		}
		wg.Wait()
		var cli *uuid.UUID
		var pedido *uuid.UUID
		var soltos string
		var vivos int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) OVER (), cliente_id, pedido_id, itens_soltos::text FROM ia_pedidos_vivos WHERE tenant_id = $1 AND estado = 'aberto' LIMIT 1`, m.tenant).Scan(&vivos, &cli, &pedido, &soltos); err != nil {
			t.Fatal(err)
		}
		nome, q := "-", ""
		if cli != nil {
			nome = nomes[cli.String()]
		}
		if pedido != nil {
			var o map[string]any
			c.do("GET", "/v1/orcamentos/"+pedido.String(), nil).JSON(&o)
			for _, l := range o["itens"].([]any) {
				q += l.(map[string]any)["quantidade"].(string) + " "
			}
		}
		t.Logf("S4 rodada %d [Ana Bruno ? Ana Bruno ?] status=%v vivos=%d cliente=%s qtd=%s soltos=%s", rodada, st, vivos, nome, q, soltos)
		cancela()
	}

	// S5: cliente vinculado à conversa é inativado e há um cadastro novo com o mesmo telefone
	v := novo("Velho", "(75) 99999-0130")
	nomes[v] = "Velho"
	fv := manda("5575999990130", "s5")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET ativo = false WHERE id = $1`, v); err != nil {
		t.Fatal(err)
	}
	n := novo("Novo", "(75) 99999-0130")
	nomes[n] = "Novo"
	r = aplicar(fv)
	t.Logf("S5 vinculado inativo: %d %s", r.Status, orcamento(r))
}
