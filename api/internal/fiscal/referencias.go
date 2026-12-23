package fiscal

import (
	"fmt"
	"strings"

	"nitrous/api/internal/platform/br"
)

// OrigemDFe traz dados do XML de origem que a chave de acesso não determina.
type OrigemDFe struct {
	DocumentoEmitente string
	TipoOperacao      int
	TipoImpressao     int
}

// ValidarChave confere também as posições numéricas exigidas pelo tipo TChNFe do XSD.
func (r DFeReferenciado) ValidarChave() error {
	if err := ValidarChave(r.ChaveAcesso); err != nil {
		return err
	}
	if !br.DigitosExatos(r.ChaveAcesso[18:20], 2) {
		return fmt.Errorf("os dois dígitos verificadores do documento do emitente devem ser numéricos")
	}
	return nil
}

func baseEmitenteReferencia(doc string) string {
	if len(doc) == 14 {
		return doc[:8]
	}
	return doc
}

func (v *validador) referenciasDevolucao(n Nota) {
	devolucao := n.Modelo == 55 && n.Finalidade == 4
	if devolucao && len(n.NFeReferenciadas) > 1 {
		v.add("A NF-e de devolução aceita só uma chave no cabeçalho (rejeição 255). Para devolver itens de várias notas, informe a referência de cada item.")
	}
	porItem := false
	for _, it := range n.Itens {
		porItem = porItem || it.DFeReferenciado != nil
	}
	semReferencia := false
	var emitente string
	for i, it := range n.Itens {
		ref := it.DFeReferenciado
		if ref == nil {
			// VC02-14 exclui o retorno de vasilhame (CFOP 5.921 e 6.921).
			if devolucao && len(n.NFeReferenciadas) == 0 && it.CFOP != "5921" && it.CFOP != "6921" {
				// Sem nenhuma referência por item, uma mensagem só, que aponta o campo da tela (revisão da X-32).
				if !porItem {
					if !semReferencia {
						v.add("A NF-e de devolução precisa da nota de origem: marque «Possui NF referenciada» e informe a chave (rejeição 321).")
						semReferencia = true
					}
					continue
				}
				v.add("Item %d: informe a nota de origem no cabeçalho ou a referência deste item (rejeição 321).", i+1)
			}
			continue
		}
		if !devolucao {
			v.add("Item %d: o referenciamento por item está disponível para NF-e de devolução.", i+1)
			continue
		}
		if len(n.NFeReferenciadas) != 0 {
			v.add("Item %d: a NF-e não pode referenciar documentos no cabeçalho e por item ao mesmo tempo (rejeição 1010).", i+1)
		}
		if ref.NItem < 0 || ref.NItem > 990 {
			v.add("Item %d: o número do item de origem deve estar entre 1 e 990.", i+1)
		}
		if err := ref.ValidarChave(); err != nil {
			v.add("Item %d: referência inválida: %s.", i+1, err)
			continue
		}
		doc := ref.ChaveAcesso[6:20]
		orig, conhecida := n.OrigensDFe[ref.ChaveAcesso]
		if conhecida {
			doc = orig.DocumentoEmitente
		} else if strings.HasPrefix(doc, "000") && br.ValidCPF(doc[3:]) && !br.ValidCNPJ(doc) {
			doc = doc[3:]
		}
		base := baseEmitenteReferencia(doc)
		if conhecida && orig.TipoOperacao == 1 && n.TipoOperacao == 1 && n.Destinatario != nil &&
			base != baseEmitenteReferencia(n.Destinatario.Documento) {
			v.add("Item %d: o destinatário da devolução de saída deve ter o mesmo CNPJ base ou CPF do emitente da nota de origem de saída (rejeição 1194).", i+1)
		}
		if emitente == "" {
			emitente = base
		} else if base != emitente {
			v.add("Item %d: todas as notas de origem devem ter o mesmo CNPJ base ou CPF do emitente (rejeição 1193).", i+1)
		}
	}
}
