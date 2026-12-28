package nfse

import (
	"bytes"
	"os"
	"testing"

	"nitrous/api/internal/fiscal"
)

// Com o leiaute 1.02 desligado (o padrão), a DPS e o evento 1.01 são byte a byte os de antes do pacote nfse102-56, nos dois ambientes,
// também com o IBS/CBS, a substituição, a obra, a dedução e a imunidade. O arquivo foi gerado pelo código de origin/integracao/lote-55
// (commit 310c33e66) com estas mesmas entradas; GRAVAR_GOLDEN=1 o regrava.
func TestDPS101IgualAoAnterior(t *testing.T) {
	antes, err := os.ReadFile("testdata/dps_101_completa.golden")
	saida := casos101(t.Fatal)
	if os.Getenv("GRAVAR_GOLDEN") == "1" {
		if err := os.WriteFile("testdata/dps_101_completa.golden", saida, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(antes, saida) {
		t.Fatalf("o XML 1.01 mudou:\n%s", saida)
	}
}

// casos101 monta os XML 1.01 do golden; falhar recebe o erro de um caso que não gerou.
func casos101(falhar func(...any)) []byte {
	var saida bytes.Buffer
	imune := 2
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		grupo := dpsTeste()
		grupo.Ambiente = amb
		grupo.IBSCBS = &fiscal.IBSCBSDPS{FinalidadeConsumo: 1, IndicadorOperacao: "100301", CST: "000", Classificacao: "000001", TipoEnteGov: 2, LiberadoProducao: true}
		cheia := dpsTeste()
		cheia.Ambiente = amb
		cheia.Substituicao = &fiscal.SubstituicaoNFSe{Chave: chaveTeste(), Motivo: "99", Justificativa: "Valor do serviço informado errado"}
		cheia.Servico.Obra = &fiscal.ObraNFSe{InscricaoImobiliaria: "123456", CIB: "A1B2C3D4"}
		cheia.Servico.InformacoesComplementares = "Primeira linha\nsegunda linha"
		cheia.ISSQN.Tributacao, cheia.ISSQN.Aliquota, cheia.ISSQN.TipoImunidade = 2, "", &imune
		for _, n := range []fiscal.DPS{grupo, cheia} {
			b, _, err := GerarDPS(n)
			if err != nil {
				falhar(err)
			}
			saida.Write(b)
			saida.WriteByte('\n')
		}
		b, _, err := GerarCancelamento(amb, eventoTeste())
		if err != nil {
			falhar(err)
		}
		saida.Write(b)
		saida.WriteByte('\n')
	}
	return saida.Bytes()
}
