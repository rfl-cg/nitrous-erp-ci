package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// ROB-72 (3.ª fatia do ROB-53): coluna jsonb com formato que não cabe no destino (o jsonb não guarda texto torto, só um valor de
// outro tipo, como um formato antigo) deixa de virar «vazio» em mensageria e canais. Os casos de integrações (configuração da
// conexão) e dos jobs do canal são testes sem banco, nos pacotes (integracoes/config_ilegivel_test.go e canais/json_ilegivel_test.go).

// Credencial do canal que abre mas não é um objeto: o envio falha dizendo «credenciais ilegíveis» e nada vai ao provedor.
func TestROB72MensageriaCredenciaisIlegiveisFalhamOEnvio(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Rob72 Msg", 0)
	x.consentir(t, "75999990072", "concedido")
	// a mesma chave de desenvolvimento do harness (veja seg16_cofre_test.go:23): o que o teste cifra o app abre
	cofre, err := segredo.DaConfiguracao("", false, jwtTesteSeg16)
	if err != nil {
		t.Fatal(err)
	}
	var canal uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, x.tenant).Scan(&canal); err != nil {
		t.Fatal(err)
	}
	cif, err := cofre.Cifrar([]byte(`"formato antigo"`), "msgcanal:"+x.tenant.String()+":"+canal.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_canais SET credenciais_cifradas = $2 WHERE id = $1`, canal, cif); err != nil {
		t.Fatal(err)
	}
	m := x.enfileirar(t, "k-rob72", "75999990072")
	x.rodar(t)
	l := x.linha(t, m.ID)
	if l.estado != "pendente" || l.tentativas != 1 || l.erro != "credenciais_ilegiveis: as credenciais do canal estão ilegíveis" {
		t.Fatalf("credencial ilegível: %+v", l)
	}
	if n := len(x.fake.Enviadas()); n != 0 {
		t.Fatalf("o provedor recebeu %d envio(s) sem credenciais", n)
	}
}

// Itens ilegíveis de um pedido: a lista de separação segue (o pacote sai sem itens); o detalhe do pedido avisa em vez de abrir vazio.
func TestROB72SeparacaoComItensIlegiveisNaoDerrubaALista(t *testing.T) {
	x := novoCenarioPedidos(t, "Rob72 Separacao", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-72", "50", "60", "MLB72")
	x.mundo.AdicionarPedido(pedidoML("7200001", "pago", "MLB72", "CAM-72", 2, "60", "0", cpfComprador))
	x.mundo.AdicionarPedido(pedidoML("7200002", "pago", "MLB72", "CAM-72", 3, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	ids := []string{x.idDe(t, "7200001"), x.idDe(t, "7200002")}
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_pedidos SET itens = '"formato antigo"'::jsonb WHERE ext_pedido_id = '7200002'`); err != nil {
		t.Fatal(err)
	}

	r := x.c.do("POST", "/v1/canais/pedidos/separacao", map[string]any{"pedido_ids": ids})
	expect(t, r, 200)
	var l struct {
		Pacotes []struct {
			ExtPedidoID string `json:"ext_pedido_id"`
			Itens       []struct{ Codigo string }
		}
		TotalUnidades int `json:"total_unidades"`
	}
	r.JSON(&l)
	if len(l.Pacotes) != 2 || l.TotalUnidades != 2 {
		t.Fatalf("a lista devia trazer os 2 pacotes, com as 2 unidades do pedido legível: %s", r.Body)
	}
	for _, p := range l.Pacotes {
		if p.ExtPedidoID == "7200002" && len(p.Itens) != 0 {
			t.Fatalf("o pedido de itens ilegíveis sai sem itens: %+v", p)
		}
	}
	// a lista de pedidos do canal abre com os dois pedidos (o de itens ilegíveis, sem itens); só o detalhe dá o erro
	lista := x.c.do("GET", "/v1/canais/pedidos", nil)
	expect(t, lista, 200)
	var pg struct {
		Items []struct {
			ExtPedidoID string `json:"ext_pedido_id"`
			Itens       []any
		}
	}
	lista.JSON(&pg)
	if len(pg.Items) != 2 {
		t.Fatalf("a lista devia trazer os 2 pedidos: %s", lista.Body)
	}
	for _, p := range pg.Items {
		if p.ExtPedidoID == "7200002" && len(p.Itens) != 0 {
			t.Fatalf("o pedido de itens ilegíveis sai sem itens: %+v", p)
		}
	}
	if got := x.c.do("GET", "/v1/canais/pedidos/"+ids[1], nil); got.Status != 500 {
		t.Fatalf("detalhe com os itens ilegíveis: esperava 500, veio %d: %s", got.Status, got.Body)
	}
	expect(t, x.c.do("GET", "/v1/canais/pedidos/"+ids[0], nil), 200)
}

// Configuração da conta ilegível: a tela do mapa de status e das opções fiscais avisa e o salvar não grava por cima.
func TestROB72ConfigPedidosIlegivelFalhaSemRegravar(t *testing.T) {
	x := novoCenarioPedidos(t, "Rob72 Config", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	rota := "/v1/canais/contas/" + conta.String() + "/config-pedidos"
	r := x.c.do("GET", rota, nil)
	expect(t, r, 200)
	cfg := r.M()
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET config = '"formato antigo"'::jsonb WHERE id = $1`, conta); err != nil {
		t.Fatal(err)
	}
	if got := x.c.do("GET", rota, nil); got.Status != 500 {
		t.Fatalf("GET com a configuração ilegível: esperava 500, veio %d: %s", got.Status, got.Body)
	}
	if got := x.c.do("PUT", rota, cfg); got.Status != 500 {
		t.Fatalf("PUT com a configuração ilegível: esperava 500, veio %d: %s", got.Status, got.Body)
	}
	if textoSQL(t, x.h, `SELECT config::text FROM mkt_contas WHERE id = '`+conta.String()+`'`) != `"formato antigo"` {
		t.Fatal("o salvar regravou a configuração ilegível")
	}
}
