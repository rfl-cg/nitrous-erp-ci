package eventos

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Amostra devolve um exemplo do envelope de um tipo de evento, como o webhook o entrega (CON-06: «enviar exemplo» e os
// gatilhos do Zapier, Make e n8n). Os campos vêm da descrição da carga no catálogo; os valores são fixos e fictícios
// (ids determinísticos, e-mail e nomes de teste), para o exemplo servir de mapeamento sem expor dado de cliente.
// O canal «exemplo» deixa claro que não é um fato real.
func Amostra(tipo string) (EventoSistema, bool) {
	d, ok := Definir(tipo)
	if !ok {
		return EventoSistema{}, false
	}
	carga := map[string]any{}
	for _, c := range camposDaCarga(d.Carga) {
		carga[c.nome] = valorDeExemplo(tipo, c)
	}
	raw, _ := json.Marshal(carga)
	return EventoSistema{
		ID: idDeExemplo(tipo, "evento"), Seq: 1, Tipo: tipo, Versao: d.Versao, Agregado: d.Agregado, AgregadoID: idDeExemplo(tipo, "id"),
		AtorTipo: "usuario", AtorNome: "Operador de exemplo", Canal: "exemplo", Carga: raw,
		OcorridoEm: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC),
	}, true
}

type campoCarga struct {
	nome string
	dica string // o que vem entre parênteses na descrição
}

// camposDaCarga lê «id, tipo (nfe, nfce ou nfse), serie» no texto do catálogo: vírgulas dentro de parênteses não separam.
func camposDaCarga(texto string) []campoCarga {
	var out []campoCarga
	var nome, dica strings.Builder
	prof := 0
	fecha := func() {
		if n := strings.TrimSpace(nome.String()); n != "" {
			out = append(out, campoCarga{nome: n, dica: strings.TrimSpace(dica.String())})
		}
		nome.Reset()
		dica.Reset()
	}
	for _, r := range texto {
		switch {
		case r == '(':
			prof++
		case r == ')':
			if prof > 0 {
				prof--
			}
		case r == ',' && prof == 0:
			fecha()
		case prof > 0:
			dica.WriteRune(r)
		default:
			nome.WriteRune(r)
		}
	}
	fecha()
	return out
}

func idDeExemplo(tipo, campo string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("nitrous-exemplo/"+tipo+"/"+campo))
}

// valorDeExemplo escolhe um valor pelo nome do campo: ids, dinheiro (texto decimal, como na carga real), datas, números e texto.
func valorDeExemplo(tipo string, c campoCarga) any {
	n := c.nome
	switch {
	case n == "tipo" && c.dica != "":
		// «nfe, nfce ou nfse» / «pagar ou receber»: a primeira opção
		return strings.TrimSpace(strings.FieldsFunc(c.dica, func(r rune) bool { return r == ',' || r == ' ' })[0])
	case n == "id" || strings.HasSuffix(n, "_id"):
		return idDeExemplo(tipo, n).String()
	case n == "total" || n == "valor" || strings.HasPrefix(n, "valor_") || n == "saldo" || n == "minimo":
		return "150.00"
	case n == "vencimento" || n == "data" || n == "valido_ate":
		return "2026-01-30"
	case n == "numero" || n == "serie" || n == "numero_venda" || n == "paradas" || n == "passo_dias" || n == "falhas_seguidas":
		return 1
	case n == "dias":
		if tipo == LancamentoVencido {
			return -3
		}
		return 3
	case n == "atraso":
		return 3
	case n == "parcial" || n == "volta_orcamento" || n == "automatico" || n == "sino" || n == "email":
		return false
	case n == "de" || n == "para" || n == "situacao":
		return "Em aberto"
	case n == "etapa":
		if strings.HasPrefix(tipo, "orcamento") {
			return "orcamento"
		}
		return "venda"
	case n == "status":
		return "autorizada"
	case n == "chave":
		return strings.Repeat("0", 44)
	case n == "itens" || n == "destinatarios":
		return []any{}
	case n == "papel":
		return strings.SplitN(tipo, ".", 2)[0]
	case n == "nome" || n == "titulo":
		return "Exemplo"
	case n == "codigo":
		return "EX-001"
	case n == "tipo":
		return strings.SplitN(tipo, ".", 2)[0]
	}
	return "exemplo"
}
