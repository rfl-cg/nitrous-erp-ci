package sefaz

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
)

// Origem: https://dfe-portal.svrs.rs.gov.br/Nfe/Servicos e /Nfce/Servicos,
// consultadas em 08/11/2026. Endereços explícitos, sem construir URLs por hipótese.
// BA (55/65) e Ambiente Nacional reconferidos em 11/11/2026: veja ORIGEM.md.
//
//go:embed urls.json
var tabelaJSON []byte
var tabela = func() map[string]string {
	v := map[string]string{}
	if err := json.Unmarshal(tabelaJSON, &v); err != nil {
		panic(err)
	}
	return v
}()

func URLServico(uf string, amb fiscal.Ambiente, modelo int, servico, contingencia string) (string, error) {
	return URLServicoPerfil(uf, amb, modelo, servico, contingencia, false)
}

// URLServicoPerfil é URLServico com o perfil de emissor. X-41, NT 2026.007: a NF-e do contribuinte exclusivo de IBS/CBS sem IE é
// autorizada na SVRS em qualquer UF (autorização, consulta, eventos e status); só a manifestação e a distribuição seguem no Ambiente Nacional.
func URLServicoPerfil(uf string, amb fiscal.Ambiente, modelo int, servico, contingencia string, exclusivoIBSCBS bool) (string, error) {
	if !br.UFValida(uf) {
		return "", fmt.Errorf("UF inválida")
	}
	if amb != fiscal.Producao && amb != fiscal.Homologacao {
		return "", fmt.Errorf("ambiente inválido")
	}
	if (servico == "Manifestacao" || servico == "Distribuicao") && modelo == 55 && contingencia == "" {
		return urlNacional(amb, servico), nil
	}
	autorizador := uf
	if exclusivoIBSCBS && modelo == 55 && contingencia == "" && servico != "ConsultaCadastro" {
		autorizador = "SVRS"
	} else if servico == "ConsultaCadastro" && modelo == 55 && contingencia == "" {
		switch uf {
		case "AC", "ES", "RN", "PB", "SC":
			autorizador = "SVRS"
		}
	} else if modelo == 55 {
		switch uf {
		case "MA":
			autorizador = "SVAN"
		case "AC", "AL", "AP", "CE", "DF", "ES", "PA", "PB", "PI", "RJ", "RN", "RO", "RR", "SC", "SE", "TO":
			autorizador = "SVRS"
		}
	} else if modelo == 65 {
		switch uf {
		case "AM", "GO", "MG", "MS", "MT", "PR", "RS", "SP":
		default:
			autorizador = "SVRS"
		}
	} else {
		return "", fmt.Errorf("modelo fiscal inválido")
	}
	if contingencia != "" {
		if modelo != 55 || (contingencia != "SVC-AN" && contingencia != "SVC-RS") {
			return "", fmt.Errorf("contingência inválida")
		}
		esperado, _, err := fiscal.SVCParaUF(uf)
		if err != nil || contingencia != esperado {
			return "", fmt.Errorf("SVC incompatível com UF")
		}
		autorizador = contingencia
	}
	u := tabela[fmt.Sprintf("%d/%s/%d/%s", modelo, autorizador, amb, servico)]
	if u == "" {
		return "", fmt.Errorf("serviço %s indisponível para %s no ambiente %d", servico, autorizador, amb)
	}
	return u, nil
}
