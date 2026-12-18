package conector

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/token"
)

// Auxiliares que mais de um conector precisa (Nuvemshop, Shopify…): ficam aqui em vez de copiados em cada pacote de canal (regra 8).

// IDSeguro confere um id do canal antes de ele ir ao caminho da URL ou a uma consulta.
func IDSeguro(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

var reChaveNoXML = regexp.MustCompile(`(?:Id="NFe|<chNFe>)(\d{44})`)

// ConferirNFe é a conferência que todo canal faz antes de enviar a nota: a chave tem 44 dígitos e está dentro do XML (os canais a
// leem de lá). Devolve ErrRegra com a mensagem para o vendedor.
func ConferirNFe(chave string, xml []byte) error {
	if !br.DigitosExatos(chave, 44) {
		return &ErrRegra{Codigo: "chave", Msg: "A chave de acesso da nota não tem 44 dígitos."}
	}
	if !bytes.Contains(xml, []byte(chave)) {
		return &ErrRegra{Codigo: "xml", Msg: "O XML da nota não corresponde à chave de acesso informada."}
	}
	return nil
}

// ChaveNoXML devolve a chave de acesso de 44 dígitos que o XML da NF-e traz (Id="NFe…" ou <chNFe>), ou "". Os servidores falsos
// dos canais a usam para conferir a chave informada.
func ChaveNoXML(xml []byte) string {
	if m := reChaveNoXML.FindSubmatch(xml); m != nil {
		return string(m[1])
	}
	return ""
}

// JSONNumero é um número JSON já formatado (sem aspas), para o preço sair como 12.90 e não como texto.
type JSONNumero string

func (n JSONNumero) MarshalJSON() ([]byte, error) { return []byte(n), nil }

// UFDe devolve a sigla do estado: a Nuvemshop manda o nome («São Paulo») em province; a sigla vale quando já vem assim.
func UFDe(codigo, nome string) string {
	for _, s := range []string{codigo, nome} {
		s = strings.TrimSpace(s)
		if len(s) == 2 {
			return strings.ToUpper(s)
		}
	}
	return br.UFDeNome(nome)
}

// DocumentoDoComprador normaliza o CPF ou CNPJ que o canal informa (e o da loja conectada): sem rótulo nem pontuação e, no
// CNPJ alfanumérico, com as letras em maiúsculas (br.Doc). Documento só numérico sai igual a br.Digits. Texto solto antes ou
// depois de um documento válido («529.982.247-25 (meu)») é deixado de lado. Sem nenhum dígito («isento») sai vazio. Não
// valida: quem chama confere com br.ValidDoc. Letra no meio do número nunca é descartada: um CNPJ com 3 letras viraria 11
// dígitos, que podem ser o CPF de outra pessoa (ROB-133).
func DocumentoDoComprador(bruto string) string {
	d := letrasENumeros(bruto)
	if br.ValidDoc(d) {
		return d
	}
	if n := letrasENumeros(br.SemTextoNasPontas(bruto)); br.SoDigitos(n) && br.ValidDoc(n) {
		return n
	}
	if br.Digits(d) == "" {
		return ""
	}
	return d
}

// letrasENumeros é o br.DocDeTexto sem o que o br.Doc recusa («_», «;», parênteses).
func letrasENumeros(s string) string {
	semRotulo, _ := br.DocDeTexto(s)
	return br.Doc(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, semRotulo))
}

// IDJSON devolve o id para mandar ao canal: número quando é um inteiro de 64 bits (o Mercado Livre usa número nos ids de
// variação e de pergunta, a Nuvemshop nos ids, a Shopee em item_id e model_id) e texto nos outros casos. Zeros à esquerda
// somem na conversão, como já era.
func IDJSON(s string) any {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	return s
}

// IDFlex lê um id que o canal manda como número ou como texto (o Mercado Livre, a Shopee, a Shopify, a Nuvemshop e a Tray misturam os
// dois). O número fica como veio (sem perder dígitos acima de 2^53 nem zeros à esquerda); o texto perde os espaços das pontas; null e
// vazio dão id vazio; objeto e lista dão erro «id inválido».
type IDFlex string

func (i *IDFlex) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	switch {
	case s == "null" || s == "":
		*i = ""
	case strings.HasPrefix(s, `"`):
		var t string
		if err := json.Unmarshal(b, &t); err != nil {
			return err
		}
		*i = IDFlex(strings.TrimSpace(t))
	case strings.ContainsAny(s, "{["):
		return errors.New("id inválido")
	default:
		*i = IDFlex(s)
	}
	return nil
}

// RecursoCliente identifica o aviso de privacidade de um consumidor (customers/redact e customers/data_request). Os pedidos citados entram
// como hash: o canal manda um customers/redact por leva de pedidos do mesmo consumidor, e cada leva tem de ser tratada (sem eles, a
// segunda leva cairia no dedupe e no índice de pendentes da primeira). A mesma mensagem repetida continua com o mesmo recurso.
func RecursoCliente(cliente, solicitacao string, pedidos []json.RawMessage) string {
	r := "cliente:" + cliente + ":" + solicitacao
	if len(pedidos) == 0 {
		return r
	}
	ids := make([]string, 0, len(pedidos))
	for _, p := range pedidos {
		ids = append(ids, strings.Trim(strings.TrimSpace(string(p)), `"`))
	}
	slices.Sort(ids)
	return r + ":" + token.HashHex(strings.Join(ids, ","))[:16]
}

// HostDaLoja é o começo que toda plataforma com endereço de loja digitado divide (Tray, Shopify): minúsculas e sem espaços nas pontas, sem
// «https://» nem «http://», cortado no primeiro «/», «?» ou «#». Não valida nada (sem sufixo, tamanho ou regex): cada conector aplica a sua regra
// e as suas frases de erro sobre o resultado, e é essa regra que protege contra SSRF.
func HostDaLoja(s string) string {
	d := strings.ToLower(strings.TrimSpace(s))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	return d
}

// SepararEscopos quebra a lista de escopos do token («a,b, c») em itens sem espaço e sem vazios; texto vazio dá lista vazia (não nula).
func SepararEscopos(s string) []string {
	out := []string{}
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// URLDaLoja é o endereço da loja numa plataforma de lojista (Shopify, Tray): com a raiz de teste (SiteURL/BaseURL do Config, só em teste),
// «raiz/loja»; sem ela, «https://loja». Não valida a loja (cada conector aplica a sua regra antes).
func URLDaLoja(raiz, loja string) string {
	if raiz != "" {
		return raiz + "/" + loja
	}
	return "https://" + loja
}
