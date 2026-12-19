package notas

import (
	"bytes"
	"crypto/sha1" // Exigência do XMLDSig da NF-e (RSA-SHA1/SHA1).
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"nitrous/api/internal/platform/br"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// ---------- Adotar o XML da outra chave (X-09d) ----------
//
// Quando a SEFAZ responde 539 e a chave dela é a de uma nota NOSSA (a mesma numeração, outra chave), o Nitrous pode adotá-la. A regra é
// desconfiar de tudo o que veio no arquivo: o XML recebido só serve de MATÉRIA-PRIMA, e o que se grava é um nfeProc remontado.
//
//   - o XML vem da SEFAZ (distribuição por chave), nunca de quem opera a tela, e a leitura recusa comentário, instrução de
//     processamento, DTD/entidade, prefixo de namespace, segunda raiz, texto solto e qualquer filho fora do esperado (nfeProc =
//     NFe + protNFe; NFe = infNFe [+ infNFeSupl na NFC-e] + Signature);
//   - o infNFe inteiro é comparado, nó a nó, com o que o Nitrous geraria para a nota; só se ignoram Id, cNF, cDV, dhEmi, dhSaiEnt,
//     tpEmis, dhCont, xJust e infRespTec. Emissão e saída vêm do XML;
//   - a assinatura é conferida (digest do infNFe canonicalizado FORA do nfeProc, SignatureValue RSA-SHA1) e tem de ser feita pela
//     MESMA chave do A1 da loja: quem assina é o próprio Nitrous, então a confiança é a do cofre (não há raiz ICP-Brasil no projeto);
//   - o protNFe e o dhRecbto vêm da CONSULTA à SEFAZ (e o protocolo recebido junto do XML tem de coincidir com ele); o digVal do
//     protocolo tem de ser o digest do infNFe;
//   - na NFC-e, o qrCode é refeito com o CSC da loja e tem de ser idêntico.

const (
	nsNFe  = "http://www.portalfiscal.inf.br/nfe"
	nsDSig = "http://www.w3.org/2000/09/xmldsig#"

	tamanhoMaxXMLAdocao = 2 << 20
	maxDiferencasAdocao = 12
)

// recusaAdocao é o motivo de o XML da outra chave não ser a nota daqui; diferencas lista o que não bate (para a tela).
type recusaAdocao struct {
	motivo     string
	diferencas []string
}

func (r *recusaAdocao) Error() string { return r.motivo }

// paraErro vira 422: a mensagem diz o motivo e cada diferença sai como campo diferenca_NN (ordenável) do problema.
func (r *recusaAdocao) paraErro() error {
	campos := map[string]string{}
	for i, d := range r.diferencas {
		campos[fmt.Sprintf("diferenca_%02d", i+1)] = d
	}
	return &apperr.Error{Kind: apperr.KindInvalid, Code: "adocao_recusada", Msg: "O XML da outra chave não é desta nota: " + r.motivo + ".", Fields: campos}
}

func recusa(f string, a ...any) *recusaAdocao { return &recusaAdocao{motivo: fmt.Sprintf(f, a...)} }

// conferenciaAdocao reúne o que se confere contra o XML recebido.
type conferenciaAdocao struct {
	nota     NotaFiscal
	cnpj     string            // CNPJ do emitente (a loja)
	uf       string            // UF do emitente
	chave    string            // a chave que a SEFAZ tem para a numeração (divergência)
	local    *etree.Element    // infNFe que o Nitrous geraria para a nota
	cert     *x509.Certificate // folha do A1 da loja; nil só no simulador (que não assina)
	nfce     *sefaz.ConfigNFCe // IDToken, CSC e URLs para refazer o qrCode; nil na NF-e e no simulador
	consulta fiscal.Retorno    // resposta da consulta da chave
	simulado bool
}

// adocaoVerificada é o que se grava depois de tudo conferido.
type adocaoVerificada struct {
	chave, cnf, protocolo, motivo string
	cstat                         int
	emissao                       time.Time
	dataSaida                     *time.Time
	recebidoEm                    time.Time
	proc                          []byte
}

// lerXMLAdocao lê o XML recebido com os limites e as recusas de entrada (tamanho, DTD/entidade, instrução, comentário).
func lerXMLAdocao(b []byte) (*etree.Document, *recusaAdocao) {
	if len(b) == 0 || len(b) > tamanhoMaxXMLAdocao {
		return nil, recusa("o arquivo está vazio ou é grande demais")
	}
	baixo := bytes.ToLower(b)
	if bytes.Contains(baixo, []byte("<!doctype")) || bytes.Contains(baixo, []byte("<!entity")) {
		return nil, recusa("o XML traz DTD ou entidade")
	}
	d := etree.NewDocument()
	// Por padrão o etree funde atributos repetidos (fica o último valor, sem aviso): a higiene precisa vê-los para recusar.
	d.ReadSettings.PreserveDuplicateAttrs = true
	if err := d.ReadFromBytes(b); err != nil {
		return nil, recusa("não é um XML válido")
	}
	for _, t := range d.Child {
		switch v := t.(type) {
		case *etree.Element:
		case *etree.CharData:
			if !v.IsWhitespace() {
				return nil, recusa("há texto fora da raiz do XML")
			}
		case *etree.ProcInst:
			if v.Target != "xml" {
				return nil, recusa("o XML traz instrução de processamento")
			}
		default:
			return nil, recusa("o XML traz comentário ou diretiva fora da raiz")
		}
	}
	if len(d.ChildElements()) != 1 {
		return nil, recusa("o XML tem mais de uma raiz")
	}
	return d, nil
}

// higiene percorre o ramo e recusa comentário, instrução, diretiva, prefixo de namespace, declaração de namespace no meio da árvore,
// atributo repetido e texto solto ao lado de elementos filhos.
func higiene(e *etree.Element, raiz bool) *recusaAdocao {
	if e.Space != "" {
		return recusa("o elemento %s usa prefixo de namespace", e.Tag)
	}
	// Atributo repetido (mesmo namespace e nome local) não se decide: o mapa de atributos ficaria com o último.
	vistos := map[string]bool{}
	for _, a := range e.Attr {
		chave := a.Space + ":" + a.Key
		if vistos[chave] {
			return recusa("o elemento %s repete o atributo %s", e.Tag, a.Key)
		}
		vistos[chave] = true
	}
	for _, a := range e.Attr {
		if a.Space == "xmlns" || (a.Space == "" && a.Key == "xmlns") {
			// Só o namespace padrão da NF-e (nfeProc, NFe, protNFe) e o do XMLDSig (Signature): nada de prefixos nem de outros.
			okNFe := a.Space == "" && a.Value == nsNFe && (raiz || e.Tag == "NFe" || e.Tag == "protNFe")
			okSig := a.Space == "" && a.Value == nsDSig && e.Tag == "Signature"
			if !okNFe && !okSig {
				return recusa("o elemento %s declara um namespace não permitido", e.Tag)
			}
			continue
		}
		if a.Space != "" {
			return recusa("o atributo %s:%s tem namespace", a.Space, a.Key)
		}
	}
	temFilho := len(e.ChildElements()) > 0
	for _, t := range e.Child {
		switch v := t.(type) {
		case *etree.Element:
			if r := higiene(v, false); r != nil {
				return r
			}
		case *etree.CharData:
			if temFilho && !v.IsWhitespace() {
				return recusa("o elemento %s mistura texto com elementos", e.Tag)
			}
		default:
			return recusa("o elemento %s traz comentário ou instrução de processamento", e.Tag)
		}
	}
	return nil
}

func filhosExatos(e *etree.Element, nomes ...string) *recusaAdocao {
	var tem []string
	for _, f := range e.ChildElements() {
		tem = append(tem, f.Tag)
	}
	if !slices.Equal(tem, nomes) {
		return recusa("o grupo %s deveria ter exatamente [%s] e tem [%s]", e.Tag, strings.Join(nomes, ", "), strings.Join(tem, ", "))
	}
	return nil
}

func soAtributos(e *etree.Element, permitidos ...string) *recusaAdocao {
	for _, a := range e.Attr {
		if a.Space == "" && a.Key == "xmlns" {
			continue
		}
		if !slices.Contains(permitidos, a.Key) {
			return recusa("o elemento %s tem o atributo inesperado %s", e.Tag, a.Key)
		}
	}
	return nil
}

func textoDe(e *etree.Element, caminho ...string) string {
	if f := filho(e, caminho...); f != nil {
		return strings.TrimSpace(f.Text())
	}
	return ""
}

// conferirAdocao faz todas as conferências e devolve o nfeProc remontado. A primeira falha não-estrutural de comparação junta
// todas as diferenças do infNFe, para a tela mostrar o que não bate.
func conferirAdocao(recebido []byte, c conferenciaAdocao) (adocaoVerificada, *recusaAdocao) {
	var v adocaoVerificada
	d, rec := lerXMLAdocao(recebido)
	if rec != nil {
		return v, rec
	}
	raiz := d.Root()
	if raiz.Tag != "nfeProc" || raiz.NamespaceURI() != nsNFe {
		return v, recusa("a raiz do XML não é o nfeProc da NF-e")
	}
	if rec := soAtributos(raiz, "versao"); rec != nil {
		return v, rec
	}
	if rec := higiene(raiz, true); rec != nil {
		return v, rec
	}
	if rec := filhosExatos(raiz, "NFe", "protNFe"); rec != nil {
		return v, rec
	}
	nfe, protRecebido := raiz.SelectElement("NFe"), raiz.SelectElement("protNFe")
	if rec := soAtributos(nfe); rec != nil {
		return v, rec
	}
	nomes := []string{"infNFe", "Signature"}
	if c.nota.Modelo == NFCe {
		nomes = []string{"infNFe", "infNFeSupl", "Signature"}
	}
	if c.simulado { // o simulador não assina
		nomes = slices.DeleteFunc(nomes, func(n string) bool { return n == "Signature" })
	}
	if rec := filhosExatos(nfe, nomes...); rec != nil {
		return v, rec
	}
	inf := nfe.SelectElement("infNFe")
	if rec := soAtributos(inf, "Id", "versao"); rec != nil {
		return v, rec
	}
	if inf.SelectAttrValue("versao", "") != "4.00" {
		return v, recusa("a versão do leiaute não é a 4.00")
	}
	id := inf.SelectAttrValue("Id", "")
	if !strings.HasPrefix(id, "NFe") || sefaz.ValidarChave(id[min(3, len(id)):]) != nil {
		return v, recusa("o Id do infNFe não é uma chave de acesso válida")
	}
	v.chave = id[3:]
	if v.chave != c.chave {
		return v, recusa("a chave do XML (%s) não é a que a SEFAZ tem para a numeração (%s)", v.chave, c.chave)
	}
	// A chave guarda UF, mês, CNPJ, modelo, série, número, tipo de emissão e cNF: confere tudo o que identifica a nota.
	k := v.chave
	if k[:2] != br.CodigoUF(c.uf) || k[6:20] != c.cnpj || k[20:22] != strconv.Itoa(c.nota.Modelo) ||
		k[22:25] != fmt.Sprintf("%03d", c.nota.Serie) || k[25:34] != fmt.Sprintf("%09d", c.nota.Numero) {
		return v, recusa("a chave é de outra UF, empresa, modelo, série ou número")
	}
	if k[34:35] != "1" || textoDe(inf, "ide", "tpEmis") != "1" {
		return v, recusa("só se adota nota de emissão normal (tpEmis 1); contingência segue o fluxo próprio")
	}
	if filho(inf, "ide", "dhCont") != nil || filho(inf, "ide", "xJust") != nil {
		return v, recusa("a nota traz data e justificativa de contingência")
	}
	if textoDe(inf, "ide", "cNF") != k[35:43] || textoDe(inf, "ide", "cDV") != k[43:] {
		return v, recusa("o cNF ou o dígito verificador do XML não são os da chave")
	}
	if textoDe(inf, "ide", "mod") != strconv.Itoa(c.nota.Modelo) || textoDe(inf, "ide", "serie") != strconv.Itoa(c.nota.Serie) ||
		textoDe(inf, "ide", "nNF") != strconv.FormatInt(c.nota.Numero, 10) || textoDe(inf, "emit", "CNPJ") != c.cnpj {
		return v, recusa("modelo, série, número ou CNPJ do emitente não são os da nota")
	}
	if textoDe(inf, "ide", "tpAmb") != strconv.Itoa(c.nota.Ambiente) {
		return v, recusa("o ambiente do XML não é o da nota")
	}
	var err error
	if v.emissao, err = time.Parse(time.RFC3339, textoDe(inf, "ide", "dhEmi")); err != nil {
		return v, recusa("a data de emissão do XML é inválida")
	}
	if v.emissao.Format("0601") != k[2:6] {
		return v, recusa("o mês da chave não é o da data de emissão do XML")
	}
	if v.emissao.After(time.Now().Add(5 * time.Minute)) {
		return v, recusa("a data de emissão do XML está no futuro")
	}
	if s := textoDe(inf, "ide", "dhSaiEnt"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil || c.nota.Modelo != NFe {
			return v, recusa("a data de saída do XML é inválida")
		}
		v.dataSaida = &t
	}
	v.cnf = k[35:43]

	// O documento inteiro: tudo o que não for a lista ignorada precisa ser idêntico ao que o Nitrous geraria.
	if difs, total := compararInfNFe(c.local, inf); total > 0 {
		r := recusa("%s entre o XML autorizado e a nota daqui", texto.Plural(total, "diferença", "diferenças"))
		r.diferencas = difs
		return v, r
	}

	// O NFe é remontado FORA do nfeProc (sem comentários nem vizinhos), e o digest/assinatura valem para ele.
	doc := etree.NewDocument()
	nova := doc.CreateElement("NFe")
	nova.CreateAttr("xmlns", nsNFe)
	for _, f := range nfe.ChildElements() {
		nova.AddChild(f.Copy())
	}
	infNova := nova.SelectElement("infNFe")
	canon, err := dsig.MakeC14N10RecCanonicalizer().Canonicalize(infNova)
	if err != nil {
		return v, recusa("não foi possível canonicalizar o infNFe")
	}
	h := sha1.Sum(canon)
	digest := base64.StdEncoding.EncodeToString(h[:])
	if !c.simulado {
		if rec := verificarAssinatura(nova, v.chave, c.cert); rec != nil {
			return v, rec
		}
	}
	if c.nota.Modelo == NFCe && !c.simulado {
		if rec := conferirQRCode(nova.SelectElement("infNFeSupl"), v.chave, c); rec != nil {
			return v, rec
		}
	}

	// Protocolo: o da consulta à SEFAZ. O que veio junto do XML só serve de conferência.
	prot, rec := protocoloDaConsulta(c, v.chave, digest)
	if rec != nil {
		return v, rec
	}
	if rec := conferirProtocoloRecebido(protRecebido, prot); rec != nil {
		return v, rec
	}
	info := prot.SelectElement("infProt")
	v.cstat, _ = strconv.Atoi(textoDe(info, "cStat"))
	v.protocolo = textoDe(info, "nProt")
	v.motivo = textoDe(info, "xMotivo")
	if v.recebidoEm, err = time.Parse(time.RFC3339, textoDe(info, "dhRecbto")); err != nil {
		return v, recusa("a data de recebimento do protocolo é inválida")
	}

	out := etree.NewDocument()
	out.CreateProcInst("xml", `version="1.0" encoding="UTF-8"`)
	proc := out.CreateElement("nfeProc")
	proc.CreateAttr("xmlns", nsNFe)
	proc.CreateAttr("versao", "4.00")
	semNS := nova.Copy()
	semNS.RemoveAttr("xmlns")
	proc.AddChild(semNS)
	proc.AddChild(prot.Copy())
	b, err := out.WriteToBytes()
	if err != nil {
		return v, recusa("não foi possível remontar o nfeProc")
	}
	v.proc = b
	return v, nil
}

// protocoloDaConsulta devolve o protNFe da resposta da consulta, conferido: autorizada, chave, ambiente, protocolo e digVal.
func protocoloDaConsulta(c conferenciaAdocao, chave, digest string) (*etree.Element, *recusaAdocao) {
	if !c.consulta.Autorizada() {
		return nil, recusa("a SEFAZ não confirma esta chave como autorizada na consulta (cStat %d)", c.consulta.CStat)
	}
	if c.consulta.Protocolo == "" {
		return nil, recusa("a consulta da SEFAZ não traz o número do protocolo")
	}
	d, rec := lerXMLAdocao(c.consulta.XMLResposta)
	if rec != nil {
		return nil, recusa("a resposta da consulta é inválida")
	}
	var achados []*etree.Element
	var busca func(*etree.Element)
	busca = func(e *etree.Element) {
		if e.Tag == "protNFe" {
			achados = append(achados, e)
			return
		}
		for _, f := range e.ChildElements() {
			busca(f)
		}
	}
	busca(d.Root())
	if len(achados) != 1 {
		return nil, recusa("a resposta da consulta deveria trazer um protocolo (protNFe) e trouxe %d", len(achados))
	}
	prot := achados[0]
	if r := higiene(prot, true); r != nil {
		return nil, recusa("o protocolo da consulta é inválido")
	}
	info := prot.SelectElement("infProt")
	if info == nil {
		return nil, recusa("o protocolo da consulta não tem infProt")
	}
	if textoDe(info, "chNFe") != chave || textoDe(info, "nProt") != c.consulta.Protocolo || textoDe(info, "tpAmb") != strconv.Itoa(c.nota.Ambiente) ||
		textoDe(info, "cStat") != strconv.Itoa(c.consulta.CStat) {
		return nil, recusa("o protocolo da consulta não é desta chave")
	}
	if dv := textoDe(info, "digVal"); dv != digest && !(c.simulado && dv == "") {
		return nil, recusa("o digest do protocolo da SEFAZ não é o do infNFe recebido")
	}
	return prot, nil
}

// conferirProtocoloRecebido compara o protNFe que veio junto do XML com o da consulta: qualquer diferença (dhRecbto forjado, outro
// protocolo, outra chave) recusa. Nada dele é gravado.
func conferirProtocoloRecebido(recebido, consulta *etree.Element) *recusaAdocao {
	a, b := recebido.SelectElement("infProt"), consulta.SelectElement("infProt")
	if a == nil || b == nil {
		return recusa("o protocolo recebido junto do XML não tem infProt")
	}
	for _, campo := range []string{"chNFe", "nProt", "dhRecbto", "cStat", "tpAmb"} {
		if textoDe(a, campo) != textoDe(b, campo) {
			return recusa("o protocolo que veio no XML difere do confirmado pela SEFAZ (%s)", campo)
		}
	}
	if dv := textoDe(a, "digVal"); dv != "" && dv != textoDe(b, "digVal") {
		return recusa("o protocolo que veio no XML difere do confirmado pela SEFAZ (digVal)")
	}
	return nil
}

// verificarAssinatura confere a Signature do NFe remontado pelo perfil estrito da verificação única (`sefaz.VerificarAssinaturaEstrita`):
// estrutura fixa, digest do infNFe, RSA-SHA1 do SignedInfo e a chave pública, que tem de ser a do A1 da loja.
func verificarAssinatura(nfe *etree.Element, chave string, esperado *x509.Certificate) *recusaAdocao {
	if err := sefaz.VerificarAssinaturaEstrita(nfe, "NFe"+chave, esperado); err != nil {
		return recusa("%s", strings.TrimPrefix(err.Error(), sefaz.ErrAssinatura.Error()+": "))
	}
	return nil
}

// conferirQRCode refaz o QR online da chave e confere a URL da UF.
func conferirQRCode(sup *etree.Element, chave string, c conferenciaAdocao) *recusaAdocao {
	if c.nfce == nil {
		return recusa("não foi possível conferir o QR Code desta nota (falta o CSC)")
	}
	if r := filhosExatos(sup, "qrCode", "urlChave"); r != nil {
		return r
	}
	amb := fiscal.Ambiente(c.nota.Ambiente)
	qr := textoDe(sup, "qrCode")
	esperadoV3, err := sefaz.QRCodeV3(chave, amb, c.nfce.URLQRCode)
	if err != nil || qr != esperadoV3 {
		if c.nfce.QRVersao3 && c.nfce.CSC == "" {
			return recusa("o QR Code v3 não confere com a chave, o ambiente e a URL da UF")
		}
		esperado, err := sefaz.QRCode(chave, amb, *c.nfce)
		if err != nil {
			return recusa("não foi possível refazer o QR Code desta nota")
		}
		if qr != esperado {
			return recusa("o QR Code não confere com o CSC desta loja")
		}
	}
	if textoDe(sup, "urlChave") != c.nfce.URLConsulta {
		return recusa("a URL de consulta do QR Code não é a da UF")
	}
	return nil
}

// ---------- Comparação do infNFe ----------

// copiaSemIgnorados devolve uma cópia do infNFe sem os nós que podem diferir entre a emissão que ficou na SEFAZ e a daqui.
func copiaSemIgnorados(inf *etree.Element) *etree.Element {
	c := inf.Copy()
	c.RemoveAttr("Id")
	for _, f := range c.SelectElements("infRespTec") {
		c.RemoveChild(f)
	}
	if ide := c.SelectElement("ide"); ide != nil {
		for _, t := range []string{"cNF", "cDV", "dhEmi", "dhSaiEnt", "tpEmis", "dhCont", "xJust"} {
			for _, f := range ide.SelectElements(t) {
				ide.RemoveChild(f)
			}
		}
	}
	return c
}

// compararInfNFe devolve as primeiras diferenças (até maxDiferencasAdocao, mais a linha «…e mais N» se passarem) e o total real,
// sem contar a linha de resumo.
func compararInfNFe(local, recebido *etree.Element) (difs []string, total int) {
	extra := 0
	registra := func(s string) {
		total++
		if len(difs) < maxDiferencasAdocao {
			difs = append(difs, s)
		} else {
			extra++
		}
	}
	compararNo(copiaSemIgnorados(local), copiaSemIgnorados(recebido), "infNFe", registra)
	if extra > 0 {
		difs = append(difs, "…e mais "+texto.Plural(extra, "diferença", "diferenças"))
	}
	return difs, total
}

func valorCurto(s string) string {
	return "«" + texto.Reticencias(strings.TrimSpace(s), 61) + "»" // até 60 runas e o «…»
}

func atributosDe(e *etree.Element) map[string]string {
	m := map[string]string{}
	for _, a := range e.Attr {
		m[a.Key] = a.Value
	}
	return m
}

func compararNo(a, b *etree.Element, caminho string, registra func(string)) {
	for k, va := range atributosDe(a) {
		if vb, ok := atributosDe(b)[k]; !ok || vb != va {
			registra(fmt.Sprintf("%s@%s: local %s, SEFAZ %s", caminho, k, valorCurto(va), valorCurto(atributosDe(b)[k])))
		}
	}
	for k, vb := range atributosDe(b) {
		if _, ok := atributosDe(a)[k]; !ok {
			registra(fmt.Sprintf("%s@%s: local sem o atributo, SEFAZ %s", caminho, k, valorCurto(vb)))
		}
	}
	fa, fb := a.ChildElements(), b.ChildElements()
	if len(fa) == 0 && len(fb) == 0 {
		if a.Text() != b.Text() {
			registra(fmt.Sprintf("%s: local %s, SEFAZ %s", caminho, valorCurto(a.Text()), valorCurto(b.Text())))
		}
		return
	}
	if len(fa) == 0 || len(fb) == 0 {
		registra(fmt.Sprintf("%s: o grupo existe só de um lado (local %d, SEFAZ %d elementos)", caminho, len(fa), len(fb)))
		return
	}
	// Elementos pareados em ordem; os repetidos (det, detPag, obsCont…) ganham o ordinal no caminho.
	contaA, contaB := map[string]int{}, map[string]int{}
	for _, f := range fa {
		contaA[f.Tag]++
	}
	for _, f := range fb {
		contaB[f.Tag]++
	}
	n := min(len(fa), len(fb))
	visto := map[string]int{}
	for i := 0; i < n; i++ {
		x, y := fa[i], fb[i]
		visto[x.Tag]++
		nome := x.Tag
		if contaA[x.Tag] > 1 || contaB[x.Tag] > 1 {
			nome = fmt.Sprintf("%s[%d]", x.Tag, visto[x.Tag])
		}
		if x.Tag != y.Tag {
			registra(fmt.Sprintf("%s/%s: local tem <%s>, SEFAZ tem <%s> nesta posição", caminho, nome, x.Tag, y.Tag))
			continue
		}
		compararNo(x, y, caminho+"/"+nome, registra)
	}
	for i := n; i < len(fa); i++ {
		registra(fmt.Sprintf("%s/%s: existe só na nota local", caminho, fa[i].Tag))
	}
	for i := n; i < len(fb); i++ {
		registra(fmt.Sprintf("%s/%s: existe só no XML da SEFAZ", caminho, fb[i].Tag))
	}
}
