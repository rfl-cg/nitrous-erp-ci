package notas

import (
	"bytes"
	"encoding/xml"
	"io"
	"reflect"
	"strings"

	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

type formaXML struct {
	filhos    map[string]*formaXML
	atributos map[string]bool
	repetivel bool
}

var formasRaizNFe = map[string]*formaXML{
	"nfeProc": formaDoTipoXML(reflect.TypeFor[nfexml.Proc]()),
	"NFe":     formaDoTipoXML(reflect.TypeFor[nfexml.NFe]()),
}

// formaDoTipoXML deriva a cardinalidade da projeção usada pelo encoding/xml.
// Os campos da NF-e usam nomes locais e tags sem caminhos; só slices podem
// aparecer várias vezes, com os campos de cada item conferidos separadamente.
func formaDoTipoXML(tipo reflect.Type) *formaXML {
	forma := &formaXML{repetivel: tipo.Kind() == reflect.Slice && tipo.Elem().Kind() != reflect.Uint8}
	if forma.repetivel {
		tipo = tipo.Elem()
	}
	if tipo.Kind() != reflect.Struct {
		return forma
	}
	forma.filhos = make(map[string]*formaXML)
	for campo := range tipo.Fields() {
		nome, modo, _ := strings.Cut(campo.Tag.Get("xml"), ",")
		if campo.Name == "XMLName" || nome == "" || nome == "-" {
			continue
		}
		if modo == "attr" {
			if forma.atributos == nil {
				forma.atributos = make(map[string]bool)
			}
			forma.atributos[nome] = true
		} else {
			forma.filhos[nome] = formaDoTipoXML(campo.Type)
		}
	}
	return forma
}

// validarDocumentoXML lê até o fim, inclusive o conteúdo que Unmarshal ignora
// após a raiz. Recusa valores repetidos que o decoder sobrescreveria ou mesclaria.
func validarDocumentoXML(conteudo []byte) (string, error) {
	conteudo = texto.SemBOMBytes(conteudo)
	d := xml.NewDecoder(bytes.NewReader(conteudo))
	invalido := apperr.InvalidMsg("Envie um documento XML completo, com uma única raiz, sem DTD ou dados após a raiz.")
	repetido := apperr.InvalidMsg("O XML contém elementos ou atributos repetidos em campos de valor único da NF-e ou do protocolo.")
	type elemento struct {
		forma *formaXML
		lidos map[string]bool
	}
	var pilha []elemento
	var raiz string
	for {
		inicio := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF && raiz != "" && len(pilha) == 0 {
			return raiz, nil
		}
		if err != nil {
			return "", invalido
		}
		switch tok := tok.(type) {
		case xml.Directive:
			return "", invalido
		case xml.StartElement:
			nome := tok.Name.Local
			var forma *formaXML
			if len(pilha) == 0 {
				if raiz != "" {
					return "", invalido
				}
				raiz = nome
				forma = formasRaizNFe[nome]
			} else if pai := &pilha[len(pilha)-1]; pai.forma != nil {
				forma = pai.forma.filhos[nome]
				if forma != nil && !forma.repetivel {
					if pai.lidos[nome] {
						return "", repetido
					}
					if pai.lidos == nil {
						pai.lidos = make(map[string]bool)
					}
					pai.lidos[nome] = true
				}
			}
			if forma != nil && len(forma.atributos) > 0 {
				lidos := make(map[string]bool)
				for _, attr := range tok.Attr {
					nome := attr.Name.Local
					if forma.atributos[nome] {
						if lidos[nome] {
							return "", repetido
						}
						lidos[nome] = true
					}
				}
			}
			pilha = append(pilha, elemento{forma: forma})
		case xml.EndElement:
			pilha[len(pilha)-1] = elemento{}
			pilha = pilha[:len(pilha)-1]
		case xml.CharData:
			if len(pilha) == 0 && len(bytes.Trim(conteudo[inicio:d.InputOffset()], " \t\r\n")) != 0 {
				return "", invalido
			}
		case xml.ProcInst:
			if raiz != "" && len(pilha) == 0 && strings.EqualFold(tok.Target, "xml") {
				return "", invalido
			}
		}
	}
}
