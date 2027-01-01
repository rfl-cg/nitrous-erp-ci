package cadastros

import (
	"strings"

	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// resolverMunicipio completa o código IBGE de um endereço (IBGE-01) a partir da cidade e da UF.
//   - Código informado e válido: confere a UF; sem cidade, traz o nome oficial; com cidade diferente do nome do
//     código (a pessoa editou o texto depois de escolher), o código antigo é descartado e a cidade manda.
//   - Sem código: cidade + UF que casam exatamente (sem acento nem caixa) com um único município preenchem o código.
//     Sem casar ou ambíguo, o código fica vazio (o cadastro de importação ou antigo continua gravando) e a nota
//     pede a escolha na tela; só um código informado e inválido é erro de campo.
func resolverMunicipio(f apperr.Fields, campo string, cidade, uf, codigo *string) {
	*codigo = br.Digits(*codigo)
	if *codigo != "" {
		m, ok := ibge.PorCodigo(*codigo)
		switch {
		case !ok:
			f.Add(campo+".codigo_ibge", "Município não encontrado na tabela do IBGE. Escolha a cidade na lista.")
			return
		case *uf != "" && m.UF != *uf:
			f.Add(campo+".codigo_ibge", "O município escolhido não é do estado "+*uf+". Escolha a cidade na lista.")
			return
		case strings.TrimSpace(*cidade) == "":
			*cidade, *uf = m.Nome, m.UF
			return
		case ibge.Normalizar(*cidade) == ibge.Normalizar(m.Nome):
			if *uf == "" {
				*uf = m.UF
			}
			return
		}
		*codigo = "" // a cidade foi trocada à mão: o código antigo não vale mais
	}
	*codigo = ibge.Preencher(*uf, *cidade)
}
