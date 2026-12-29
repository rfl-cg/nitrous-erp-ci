package notasservico

// Dados da obra (construção civil) na NFS-e nacional: grupo serv/obra da DPS. Fonte oficial: Portal da NFS-e, documentação
// atual, «Anexo I — leiaute e regras da DPS/NFS-e» v1.01 (09/02/2026) e v1.02 (10/12/2026), aba RN DPS_NFS-e: E0370 (o grupo é
// obrigatório nos subitens abaixo), E0372 (não é permitido nos demais, exceto 99.01.01) e E0373 (CIB inválido); tamanhos do XSD.
//
// Fica desligado por padrão e é ligado loja a loja pelo administrador: desligado, a tela e o XML são os de sempre.

import (
	"slices"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Códigos de tributação nacional (6 números) dos serviços de construção civil; a Sefin não aceita neles o grupo «imovel» (E0931).
var codigosConstrucao = []string{"070201", "070202", "070401", "070501", "070502", "070601", "070602", "070701", "070801", "071701", "071901"}

// Códigos em que a Sefin exige o grupo de obra (E0370): os de construção civil e 14.14.03/04.
var codigosComObra = append(slices.Clone(codigosConstrucao), "141403", "141404")

// codigoObraOpcional aceita o grupo sem exigir (exceção do E0372).
const codigoObraOpcional = "990101"

const msgObraDesligada = "Os dados de obra estão desativados nesta loja. O administrador pode ativá-los em Configurações da NFS-e."

// ObraServico identifica a obra: o CNO/CEI, o CIB do imóvel ou o endereço da obra (só um dos três).
type ObraServico struct {
	CodigoObra           string `json:"codigo_obra,omitempty" required:"false" maxLength:"30" jsonschema:"número da obra no CNO ou no CEI"`
	CIB                  string `json:"cib,omitempty" required:"false" maxLength:"8" jsonschema:"código do Cadastro Imobiliário Brasileiro: 8 caracteres"`
	CEP                  string `json:"cep,omitempty" required:"false" jsonschema:"CEP do endereço da obra, do município onde o serviço é prestado"`
	Logradouro           string `json:"logradouro,omitempty" required:"false" maxLength:"255" jsonschema:"rua, avenida ou similar da obra"`
	Numero               string `json:"numero,omitempty" required:"false" maxLength:"60" jsonschema:"número do endereço da obra"`
	Complemento          string `json:"complemento,omitempty" required:"false" maxLength:"156" jsonschema:"complemento do endereço da obra"`
	Bairro               string `json:"bairro,omitempty" required:"false" maxLength:"60" jsonschema:"bairro da obra"`
	InscricaoImobiliaria string `json:"inscricao_imobiliaria,omitempty" required:"false" maxLength:"30" jsonschema:"inscrição imobiliária (IPTU) da obra, opcional"`
}

func permiteObra(codigo string) bool {
	return codigo == codigoObraOpcional || slices.Contains(codigosComObra, codigo)
}

func (o ObraServico) temEndereco() bool {
	return o.CEP != "" || o.Logradouro != "" || o.Numero != "" || o.Complemento != "" || o.Bairro != ""
}

// normalizarObra limpa e confere os dados da obra. Obra em branco é nil.
func normalizarObra(in *ObraServico, codigo string, f apperr.Fields) *ObraServico {
	if in == nil {
		return nil
	}
	// Sem quebra de linha: o XSD de produção usa TSString.
	o := ObraServico{CodigoObra: texto.Espacos(in.CodigoObra), CIB: strings.ToUpper(strings.TrimSpace(in.CIB)), CEP: br.Digits(in.CEP),
		Logradouro: texto.Espacos(in.Logradouro), Numero: texto.Espacos(in.Numero), Complemento: texto.Espacos(in.Complemento),
		Bairro: texto.Espacos(in.Bairro), InscricaoImobiliaria: texto.Espacos(in.InscricaoImobiliaria)}
	if o == (ObraServico{}) {
		return nil
	}
	if codigo != "" && !permiteObra(codigo) {
		f.Add("obra", "Os dados da obra só valem para os serviços de construção civil. Altere o código de tributação ou remova os dados da obra.")
		return &o
	}
	formas := 0
	for _, tem := range []bool{o.CodigoObra != "", o.CIB != "", o.temEndereco()} {
		if tem {
			formas++
		}
	}
	if formas != 1 {
		f.Add("obra", "Identifique a obra por apenas um destes: número do CNO/CEI, CIB ou endereço.")
		return &o
	}
	if o.CIB != "" && utf8.RuneCountInString(o.CIB) != 8 {
		f.Add("obra.cib", "O CIB tem 8 caracteres.")
	}
	if o.temEndereco() {
		if len(o.CEP) != 8 {
			f.Add("obra.cep", "O CEP da obra tem 8 números.")
		}
		if o.Logradouro == "" {
			f.Add("obra.logradouro", "Informe o logradouro da obra.")
		}
		if o.Numero == "" {
			f.Add("obra.numero", "Informe o número (ou S/N).")
		}
		if o.Bairro == "" {
			f.Add("obra.bairro", "Informe o bairro da obra.")
		}
	}
	return &o
}

// obraDPS converte para o grupo da DPS.
func (o ObraServico) obraDPS() *fiscal.ObraNFSe {
	d := &fiscal.ObraNFSe{InscricaoImobiliaria: o.InscricaoImobiliaria, CodigoObra: o.CodigoObra, CIB: o.CIB}
	if o.temEndereco() {
		d.Endereco = &fiscal.Endereco{CEP: o.CEP, Logradouro: o.Logradouro, Numero: o.Numero, Complemento: o.Complemento, Bairro: o.Bairro}
	}
	return d
}
