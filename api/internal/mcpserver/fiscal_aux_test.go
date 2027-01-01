package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"nitrous/api/internal/fiscal/notasservico"
)

// A saída da configuração da NFS-e é uma lista de campos permitidos: nem o nome nem o valor de um segredo aparecem no JSON.
func TestNfseConfigSaidaSemSegredo(t *testing.T) {
	validade := time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC)
	c := notasservico.ConfigNFSe{Layout: "nacional", Emissor: "nacional", LojaNome: "Loja",
		Certificado: &notasservico.CertificadoResumo{Titular: "SEGREDO-TITULAR", ValidoAte: validade, Situacao: "valido"}}
	c.Serie, c.IM = 1, "123"

	b, err := json.Marshal(paraNfseConfigSaida(c))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["certificado_cadastrado"] != true {
		t.Fatalf("certificado_cadastrado deveria ser true: %s", b)
	}
	if _, ok := m["certificado"]; ok {
		t.Fatalf("a chave certificado não pode existir: %s", b)
	}
	for _, proibido := range []string{"senha", "password", "pfx", "SEGREDO-TITULAR", "titular", "\"certificado\""} {
		if strings.Contains(strings.ToLower(string(b)), strings.ToLower(proibido)) {
			t.Fatalf("a saída contém %q: %s", proibido, b)
		}
	}

	sem, _ := json.Marshal(paraNfseConfigSaida(notasservico.ConfigNFSe{}))
	if !strings.Contains(string(sem), `"certificado_cadastrado":false`) {
		t.Fatalf("sem certificado deveria dizer false: %s", sem)
	}
}

// O esquema de saída da ferramenta também não declara a propriedade certificado.
func TestNfseConfigSaidaEsquemaSemCertificado(t *testing.T) {
	sch, err := jsonschema.For[NfseConfigSaida](schemaOpts)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sch.Properties["certificado"]; ok {
		t.Fatal("o esquema de saída não pode ter a propriedade certificado")
	}
	if _, ok := sch.Properties["certificado_cadastrado"]; !ok {
		t.Fatal("o esquema deveria ter certificado_cadastrado")
	}
}
