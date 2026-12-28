package sefaz

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// telas-56: o grupo exporta (ZA) passa no esquema oficial depois de infAdic; sem ele o XML é o mesmo de sempre.
func TestXSDOficialExporta(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	n := notaTeste()
	n.Destino, n.Itens[0].CFOP, n.InformacoesAdicionais = 3, "7102", "Exportacao direta"
	sem, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sem), "<exporta>") {
		t.Fatal("gerou o grupo exporta sem o local de embarque")
	}
	for _, cs := range []struct {
		nome, despacho, grupo string
	}{
		{"com_despacho", "RECINTO ALFANDEGADO", "<exporta><UFSaidaPais>SP</UFSaidaPais><xLocExporta>PORTO DE SANTOS</xLocExporta><xLocDespacho>RECINTO ALFANDEGADO</xLocDespacho></exporta>"},
		{"sem_despacho", "", "<exporta><UFSaidaPais>SP</UFSaidaPais><xLocExporta>PORTO DE SANTOS</xLocExporta></exporta>"},
	} {
		t.Run(cs.nome, func(t *testing.T) {
			n := n
			n.Exportacao = &fiscal.Exportacao{UFSaida: "SP", LocalEmbarque: "PORTO DE SANTOS", LocalDespacho: cs.despacho}
			com, _, err := GerarXML(n)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(com), "</infAdic>"+cs.grupo) || strings.Replace(string(com), cs.grupo, "", 1) != string(sem) {
				t.Fatalf("o grupo deveria entrar depois de infAdic sem mudar o resto:\n%s", com)
			}
			assinado, _, err := c.AssinarNota(n)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", assinado); err != nil {
				t.Fatalf("nfe_v4.00.xsd reprovou a nota: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), assinado))
			}
			antes := chamadas.Load()
			_, err = c.Autorizar(context.Background(), n)
			passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), assinado) })
		})
	}

	// Fora da saída para o exterior o motor recusa o grupo (rejeições 356 e 814).
	grupo := &fiscal.Exportacao{UFSaida: "SP", LocalEmbarque: "PORTO DE SANTOS"}
	interna := notaTeste()
	interna.Exportacao = grupo
	if err := fiscal.ValidarNota(interna); err == nil || !strings.Contains(err.Error(), "356") {
		t.Fatalf("operação interna com exporta deveria ser recusada: %v", err)
	}
	entrada := n
	entrada.TipoOperacao, entrada.Exportacao = 0, grupo
	if err := fiscal.ValidarNota(entrada); err == nil || !strings.Contains(err.Error(), "356") {
		t.Fatalf("entrada com exporta deveria ser recusada: %v", err)
	}
	semLocal := n
	semLocal.Exportacao = &fiscal.Exportacao{UFSaida: "EX"}
	if err := fiscal.ValidarNota(semLocal); err == nil || !strings.Contains(err.Error(), "embarque") {
		t.Fatalf("UF «EX» sem local deveria ser recusada: %v", err)
	}
}
