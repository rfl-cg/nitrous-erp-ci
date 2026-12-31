package nfse

import (
	"bytes"
	"os"
	"testing"

	"nitrous/api/internal/fiscal"
)

// Com a substituição e a obra desligadas, a DPS é byte a byte a de antes do pacote nfse-55. O arquivo de referência foi gerado pelo
// código da origin/main (commit bb0a6b75c) com estas mesmas entradas; GRAVAR_GOLDEN=1 o regrava.
func TestDPSSemSubstituicaoNemObraIgualAoAnterior(t *testing.T) {
	var saida bytes.Buffer
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		simples := dpsTeste()
		simples.Ambiente = amb
		cheia := dpsTeste()
		cheia.Ambiente = amb
		cheia.Servico.InformacoesComplementares = "Primeira linha\nsegunda linha"
		cheia.Federais = fiscal.TributosFederaisNFSe{INSS: "11.00", IRRF: "1.50", CSLL: "1.00"}
		cheia.ISSQN.Retencao = 2
		for _, n := range []fiscal.DPS{simples, cheia} {
			b, _, err := GerarDPS(n)
			if err != nil {
				t.Fatal(err)
			}
			saida.Write(b)
			saida.WriteByte('\n')
		}
	}
	const arquivo = "testdata/dps_sem_substituicao.golden"
	if os.Getenv("GRAVAR_GOLDEN") == "1" {
		if err := os.WriteFile(arquivo, saida.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	antes, err := os.ReadFile(arquivo)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(antes, saida.Bytes()) {
		t.Fatalf("a DPS mudou com as opções desligadas:\n%s", saida.String())
	}
}
