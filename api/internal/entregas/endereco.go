package entregas

import (
	"encoding/json"
	"strings"

	"nitrous/api/internal/platform/endereco"
)

// lateralEnderecoCadastro junta o endereço principal do cliente (alias en) a uma consulta que já tem pedidos p. O endereço de
// entrega do próprio pedido, quando há, manda sobre ele: veja enderecoDaParada.
var lateralEnderecoCadastro = endereco.Lateral("en", "p.cliente_id", endereco.CEP, endereco.Logradouro, endereco.Numero, endereco.Bairro, endereco.Cidade, endereco.UF)

// lateralEnderecoLista traz o bairro e a cidade do endereço principal do cliente (alias e) para a lista de vendas a entregar.
var lateralEnderecoLista = endereco.Lateral("e", "p.cliente_id", endereco.Bairro, endereco.Cidade)

type enderecoParada struct{ Logradouro, Numero, Bairro, Cidade, UF, CEP string }

// enderecoDaParada devolve o endereço de entrega do pedido (JSON de pedidos.endereco_entrega) quando ele tem logradouro; senão, o
// do cadastro (base). O segundo valor diz se o do pedido foi usado.
func enderecoDaParada(endJSON []byte, base enderecoParada) (enderecoParada, bool) {
	if len(endJSON) == 0 {
		return base, false
	}
	var o enderecoParada
	if json.Unmarshal(endJSON, &o) != nil || strings.TrimSpace(o.Logradouro) == "" {
		return base, false
	}
	return o, true
}

// cargaDoDiaSQL é a condição «a carga é do dia p» (p é o parâmetro, ex.: «$1»): criada, saída ou alguma parada concluída nesse dia.
func cargaDoDiaSQL(p string) string {
	return `(e.created_at AT TIME ZONE 'America/Sao_Paulo')::date = ` + p + `::date OR (e.saiu_em AT TIME ZONE 'America/Sao_Paulo')::date = ` + p + `::date
		OR EXISTS (SELECT 1 FROM entrega_paradas x WHERE x.entrega_id = e.id AND (x.concluida_em AT TIME ZONE 'America/Sao_Paulo')::date = ` + p + `::date)`
}
