package aprovacaomcp

import (
	"reflect"
	"testing"
)

// MCP-68: o que a ferramenta que grava por cima apaga ou reativa sem o pedido citar tem de aparecer para quem aprova.
func TestDetalhesGravacao(t *testing.T) {
	topo := &Gravacao{Substitui: true, Padrao: map[string]string{"ativa": "sim"},
		Campos: []CampoAceito{{Nome: "id"}, {Nome: "nome"}, {Nome: "descricao"}, {Nome: "ativa"}, {Nome: "versao"}, {Nome: "cor"}}}
	envelope := &Gravacao{Envelope: "compra", Substitui: true, Mantem: []string{"numero"},
		Padrao: map[string]string{"situacao_id": "situação padrão", "fator": "1"}, De: map[string]string{"situacao_id": "situacao.id"},
		Junto: map[string]string{"motivo": "situacao_venda"},
		Campos: []CampoAceito{{Nome: "numero"}, {Nome: "frete"}, {Nome: "observacoes"}, {Nome: "situacao_id"}, {Nome: "soma"}, {Nome: "fator"},
			{Nome: "parcelas"}, {Nome: "tags"}, {Nome: "motivo"}, {Nome: "situacao_venda"},
			{Nome: "entrega", Filhos: []CampoAceito{{Nome: "cidade"}, {Nome: "uf"}}}}}
	estado := `{"id":"1","numero":7,"frete":"0.00","observacoes":"entregar cedo","situacao":{"id":"s9","nome":"Em trânsito"},"soma":true,"fator":"1.0000",
		"parcelas":[{"valor":"5"},{"valor":"5"}],"tags":["a","b"],"motivo":"atraso","entrega":{"cidade":"Goiânia","uf":""},"total":"10.00","atualizado_em":"x"}`
	casos := []struct {
		nome        string
		args, antes string
		g           *Gravacao
		want        []McpDetalhe
	}{
		{"omitido no topo se apaga e o padrão volta; id, versao e campo de leitura não aparecem",
			`{"id":"1","versao":"x","nome":"B"}`, `{"id":"1","nome":"A","descricao":"texto","ativa":false,"cor":"","total":"3","atualizado_em":"x"}`, topo,
			[]McpDetalhe{{"Nome", "A", "B"}, {"Versao", "—", "x"}, {"Descricao", "texto", vazioDepois}, {"Ativa", "não", "sim"}}},
		{"padrão igual ao de hoje não é mudança", `{"id":"1","nome":"A","descricao":"d"}`, `{"id":"1","nome":"A","descricao":"d","ativa":true}`, topo, []McpDetalhe{}},
		{"envelope: antes preenchido, omitidos, listas e objeto", `{"id":"1","compra":{"frete":"2.00"}}`, estado, envelope,
			// «motivo» fica: só se perde quando a situação para vender vem sem ele
			[]McpDetalhe{
				{"Compra › frete", "0.00", "2.00"},
				{"Compra › observacoes", "entregar cedo", vazioDepois},
				{"Compra › situacao id", "Em trânsito", "situação padrão"},
				{"Compra › soma", "sim", "não"},
				{"Compra › parcelas", "2 itens", vazioDepois},
				{"Compra › tags", "a, b", vazioDepois},
				{"Compra › entrega › cidade", "Goiânia", vazioDepois},
			}},
		{"o mantido junto se perde quando o outro vem", `{"compra":{"situacao_venda":"liberado"}}`, `{"motivo":"atraso"}`, envelope,
			[]McpDetalhe{{"Compra › situacao venda", "—", "liberado"}, {"Compra › motivo", "atraso", vazioDepois}}},
		{"nulo é omitido; lista menor avisa; situação igual some; mantido junto",
			`{"compra":{"observacoes":null,"parcelas":[{"valor":"5"}],"situacao_id":"s9","soma":true,"tags":["a","b"],"entrega":{"cidade":"Goiânia"}}}`,
			estado, &Gravacao{Envelope: "compra", Substitui: true, De: envelope.De, Junto: map[string]string{"motivo": "situacao_venda"}, Mantem: []string{"numero", "frete", "fator"},
				Campos: envelope.Campos},
			[]McpDetalhe{
				{"Compra › observacoes", "entregar cedo", vazioDepois},
				{"Compra › parcelas", "2 itens", "1 item"},
			}},
		{"ferramenta que só muda o que vem: não lista omitidos", `{"id":"1","nome":"B"}`, `{"id":"1","nome":"A","descricao":"texto"}`,
			&Gravacao{Campos: topo.Campos}, []McpDetalhe{{"Nome", "A", "B"}}},
		{"id omitido aparece pelo nome", `{"nome":"A"}`, `{"nome":"A","centro_custo_id":"c1","centro_custo_nome":"Obra","situacao":{"id":"s9","nome":"Em trânsito"}}`,
			&Gravacao{Substitui: true, De: envelope.De, Campos: []CampoAceito{{Nome: "centro_custo_id"}, {Nome: "nome"}, {Nome: "situacao_id"}}},
			[]McpDetalhe{{"Centro custo id", "Obra", vazioDepois}, {"Situacao id", "Em trânsito", vazioDepois}}},
		{"mapa livre omitido: cada chave com valor aparece", `{"id":"1","nome":"A"}`, `{"nome":"A","extras":{"placa":"ABC1D23","cor":"","lote":"7"}}`,
			&Gravacao{Substitui: true, Campos: []CampoAceito{{Nome: "nome"}, {Nome: "extras"}}},
			[]McpDetalhe{{"Extras › lote", "7", vazioDepois}, {"Extras › placa", "ABC1D23", vazioDepois}}},
		{"mapa livre enviado sem uma das chaves", `{"extras":{"lote":"8"}}`, `{"extras":{"placa":"ABC1D23","lote":"7"}}`,
			&Gravacao{Substitui: true, Campos: []CampoAceito{{Nome: "extras"}}},
			[]McpDetalhe{{"Extras › lote", "7", "8"}, {"Extras › placa", "ABC1D23", vazioDepois}}},
		{"sem o estado (não deu para ler) não inventa omitidos", `{"nome":"B"}`, ``, topo, []McpDetalhe{{"Nome", "—", "B"}}},
	}
	for _, c := range casos {
		if got := Detalhes([]byte(c.args), []byte(c.antes), c.g); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n  veio     %v\n  esperava %v", c.nome, got, c.want)
		}
	}
}

// O que o service preenche de outra fonte, ou não toca no registro travado, não aparece como apagado.
func TestDetalhesHerdadoETravado(t *testing.T) {
	g := &Gravacao{Substitui: true, SeTravado: []string{"frete"},
		Herda:  map[string]Herdado{"iss": {Com: "atividade_id", Vira: "o da atividade"}, "tomador.nome": {Com: "tomador.pessoa_id", Vira: "o do cadastro"}},
		Campos: []CampoAceito{{Nome: "atividade_id"}, {Nome: "frete"}, {Nome: "iss"}, {Nome: "tomador", Filhos: []CampoAceito{{Nome: "pessoa_id"}, {Nome: "nome"}}}}}
	estado := []byte(`{"atividade_id":"a1","frete":"9.00","iss":"2.00","travado":false,"tomador":{"pessoa_id":"p1","nome":"Obra"}}`)
	casos := []struct {
		nome, args, antes string
		want              []McpDetalhe
	}{
		{"com a outra fonte no pedido", `{"atividade_id":"a1","tomador":{"pessoa_id":"p1"}}`, string(estado),
			[]McpDetalhe{{"Frete", "9.00", vazioDepois}, {"Iss", "2.00", "o da atividade"}, {"Tomador › nome", "Obra", "o do cadastro"}}},
		{"sem a outra fonte o omitido se perde", `{"frete":"9.00","tomador":{"nome":"Obra"}}`, string(estado),
			[]McpDetalhe{{"Atividade id", "a1", vazioDepois}, {"Iss", "2.00", vazioDepois}, {"Tomador › pessoa id", "p1", vazioDepois}}},
		{"sem valor hoje não há o que herdar", `{"atividade_id":"a1","frete":"9.00"}`, `{"atividade_id":"a1","frete":"9.00","iss":""}`, []McpDetalhe{}},
		{"travado mantém", `{"atividade_id":"a1"}`, `{"atividade_id":"a1","frete":"9.00","travado":true}`, []McpDetalhe{}},
	}
	for _, c := range casos {
		if got := Detalhes([]byte(c.args), []byte(c.antes), g); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n  veio     %v\n  esperava %v", c.nome, got, c.want)
		}
	}
}

// O estado não é cortado no teto de linhas do pedido: o campo do fim da ordem continua com «antes».
func TestDetalhesEstadoGrande(t *testing.T) {
	antes := `{`
	for i := 0; i < maxLinhas+10; i++ {
		antes += `"a` + texto(float64(i)) + `":1,`
	}
	antes += `"z":"fim"}`
	got := Detalhes([]byte(`{"z":"novo"}`), []byte(antes), nil)
	if want := []McpDetalhe{{"Z", "fim", "novo"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("veio %v", got)
	}
}
