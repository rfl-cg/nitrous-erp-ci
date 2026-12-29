// Package segredo cifra dados sensíveis (certificado A1, senha, CSC) com AES-256-GCM antes de gravar no banco.
// As chaves vêm do ambiente (NITROUS_FISCAL_KEY, a atual, 32 bytes em base64; NITROUS_FISCAL_KEYS_ANTERIORES, as antigas só para abrir)
// e nunca são gravadas nem registradas em log. O primeiro byte de cada texto cifrado é o id da chave que o cifrou: trocar a chave não
// perde nada, porque as antigas continuam abrindo o que já está gravado até o comando «recifrar» passar tudo para a nova.
package segredo

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/crypto/hkdf"
)

// IDInicial é o id da primeira chave. Era a «versão» fixa do formato antigo: o que já está gravado com ela continua abrindo, sem
// nenhuma mudança nos dados.
const IDInicial byte = 1

// rotuloAssinatura separa a chave de assinar (HMAC) da chave de cifrar, mesmo saindo da mesma chave mestra.
const rotuloAssinatura = "nitrous-assinar"

type chave struct {
	aead  cipher.AEAD
	bruta []byte
	assin []byte // subchave HKDF do HMAC (Assinar)
}

// Cofre cifra e decifra. O contexto (por exemplo, tenant e loja) entra como dado autenticado:
// um texto cifrado copiado para outra linha não abre. Guarda um anel de chaves: a atual cifra, todas abrem.
type Cofre struct {
	atual  byte
	anel   map[byte]*chave
	legado bool // aceita a assinatura antiga (HMAC direto da chave) durante a transição
}

var ErrNaoConfigurado = errors.New("a chave de criptografia dos certificados (NITROUS_FISCAL_KEY) não está configurada")

// ChaveAusenteError diz que o texto foi cifrado com uma chave que não está no ambiente. Nada é apagado: basta informar a chave.
type ChaveAusenteError struct{ ID byte }

func (e *ChaveAusenteError) Error() string {
	return fmt.Sprintf("o conteúdo foi cifrado com a chave de id %d, que não está no ambiente: informe-a em NITROUS_FISCAL_KEYS_ANTERIORES (%d=base64 de 32 bytes)", e.ID, e.ID)
}

func novaChave(bruta []byte) (*chave, error) {
	if len(bruta) != 32 {
		return nil, fmt.Errorf("a chave de criptografia precisa ter 32 bytes (base64 de 32 bytes)")
	}
	b, err := aes.NewCipher(bruta)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	a, err := Subchave(bruta, rotuloAssinatura)
	if err != nil {
		return nil, err
	}
	return &chave{aead: g, bruta: append([]byte(nil), bruta...), assin: a}, nil
}

// Novo exige uma chave de exatamente 32 bytes. É o cofre de uma chave só, com o id inicial.
func Novo(bruta []byte) (*Cofre, error) {
	return NovoAnel(IDInicial, map[byte][]byte{IDInicial: bruta})
}

// NovoAnel monta o cofre com várias chaves (id → 32 bytes). A de id «atual» cifra; todas abrem. O id 0 não existe.
func NovoAnel(atual byte, chaves map[byte][]byte) (*Cofre, error) {
	c := &Cofre{atual: atual, anel: map[byte]*chave{}}
	for _, id := range slices.Sorted(maps.Keys(chaves)) { // ordem fixa: o erro é sempre o da menor chave (ROB-80)
		b := chaves[id]
		if id == 0 {
			return nil, errors.New("o id 0 não é uma chave válida (use de 1 a 255)")
		}
		k, err := novaChave(b)
		if err != nil {
			return nil, fmt.Errorf("chave de id %d: %w", id, err)
		}
		c.anel[id] = k
	}
	if c.anel[atual] == nil {
		return nil, fmt.Errorf("a chave atual (id %d) não está entre as chaves informadas", atual)
	}
	return c, nil
}

// Chaves é a configuração de ambiente do cofre.
type Chaves struct {
	Atual            string // NITROUS_FISCAL_KEY: base64 de 32 bytes; é a que cifra
	AtualID          int    // NITROUS_FISCAL_KEY_ID: id da atual (1 se vazio)
	Anteriores       string // NITROUS_FISCAL_KEYS_ANTERIORES: «id=base64» separados por vírgula; só abrem
	AssinaturaLegada bool   // NITROUS_ASSINATURA_LEGADA: aceita a assinatura antiga (HMAC direto da chave) por esta versão
}

// DaConfiguracao monta o cofre de uma chave só a partir do valor base64 da variável de ambiente.
// Fora de produção, sem chave, deriva uma chave fixa de desenvolvimento do segredo informado (nunca use em produção).
func DaConfiguracao(base64Chave string, producao bool, segredoDev string) (*Cofre, error) {
	return DaConfiguracaoAnel(Chaves{Atual: base64Chave}, producao, segredoDev)
}

// DaConfiguracaoAnel monta o cofre com a chave atual e as anteriores. As mensagens de erro dizem qual variável e qual id estão
// errados, nunca o valor.
func DaConfiguracaoAnel(cfg Chaves, producao bool, segredoDev string) (*Cofre, error) {
	id := cfg.AtualID
	if id == 0 {
		id = int(IDInicial)
	}
	if id < 1 || id > 255 {
		return nil, errors.New("NITROUS_FISCAL_KEY_ID inválido: use um número de 1 a 255")
	}
	chaves := map[byte][]byte{}
	if cfg.Atual == "" {
		if producao {
			return nil, ErrNaoConfigurado
		}
		h := sha256.Sum256([]byte("nitrous-fiscal-dev:" + segredoDev))
		chaves[byte(id)] = h[:]
	} else {
		k, err := base64.StdEncoding.DecodeString(cfg.Atual)
		if err != nil {
			return nil, fmt.Errorf("NITROUS_FISCAL_KEY inválida: use base64 de 32 bytes")
		}
		chaves[byte(id)] = k
	}
	ant, err := lerAnteriores(cfg.Anteriores)
	if err != nil {
		return nil, err
	}
	for aid, k := range ant {
		if aid == byte(id) {
			return nil, fmt.Errorf("NITROUS_FISCAL_KEYS_ANTERIORES: o id %d é o da chave atual (NITROUS_FISCAL_KEY_ID); a chave nova precisa de um id novo", aid)
		}
		chaves[aid] = k
	}
	c, err := NovoAnel(byte(id), chaves)
	if err != nil {
		return nil, err
	}
	c.legado = cfg.AssinaturaLegada
	return c, nil
}

// lerAnteriores lê «id=base64,id=base64». Aceita vírgula, ponto e vírgula ou espaço como separador.
func lerAnteriores(s string) (map[byte][]byte, error) {
	out := map[byte][]byte{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		n, v, ok := strings.Cut(p, "=")
		id, err := strconv.Atoi(strings.TrimSpace(n))
		if !ok || err != nil || id < 1 || id > 255 {
			return nil, errors.New("NITROUS_FISCAL_KEYS_ANTERIORES inválida: use «id=base64», com o id de 1 a 255")
		}
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
		if err != nil || len(k) != 32 {
			return nil, fmt.Errorf("NITROUS_FISCAL_KEYS_ANTERIORES: a chave de id %d precisa ser base64 de 32 bytes", id)
		}
		if _, dup := out[byte(id)]; dup {
			return nil, fmt.Errorf("NITROUS_FISCAL_KEYS_ANTERIORES: o id %d aparece duas vezes", id)
		}
		out[byte(id)] = k
	}
	return out, nil
}

// IDAtual é o id da chave que cifra.
func (c *Cofre) IDAtual() byte {
	if c == nil {
		return 0
	}
	return c.atual
}

// IDs lista os ids das chaves do anel, em ordem.
func (c *Cofre) IDs() []byte {
	if c == nil {
		return nil
	}
	out := make([]byte, 0, len(c.anel))
	for id := range c.anel {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Cifrar devolve id da chave | nonce | texto cifrado.
func (c *Cofre) Cifrar(texto []byte, contexto string) ([]byte, error) {
	b, _, err := c.CifrarComID(texto, contexto)
	return b, err
}

// CifrarComID é o Cifrar que também diz o id da chave usada (o primeiro byte do resultado).
func (c *Cofre) CifrarComID(texto []byte, contexto string) ([]byte, byte, error) {
	if c == nil {
		return nil, 0, ErrNaoConfigurado
	}
	k := c.anel[c.atual]
	nonce := make([]byte, k.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, 0, err
	}
	out := append([]byte{c.atual}, nonce...)
	return k.aead.Seal(out, nonce, texto, []byte(contexto)), c.atual, nil
}

// IDDe devolve o id da chave que cifrou o texto (o primeiro byte).
func IDDe(cifrado []byte) (byte, bool) {
	if len(cifrado) == 0 || cifrado[0] == 0 {
		return 0, false
	}
	return cifrado[0], true
}

// Decifrar falha, sem detalhes, se o conteúdo foi alterado ou o contexto não confere. Se a chave que cifrou não está no ambiente,
// devolve *ChaveAusenteError.
func (c *Cofre) Decifrar(cifrado []byte, contexto string) ([]byte, error) {
	if c == nil {
		return nil, ErrNaoConfigurado
	}
	id, ok := IDDe(cifrado)
	if !ok {
		return nil, errors.New("conteúdo cifrado inválido")
	}
	k := c.anel[id]
	if k == nil {
		return nil, &ChaveAusenteError{ID: id}
	}
	n := k.aead.NonceSize()
	if len(cifrado) < 1+n+k.aead.Overhead() {
		return nil, errors.New("conteúdo cifrado inválido")
	}
	texto, err := k.aead.Open(nil, cifrado[1:1+n], cifrado[1+n:], []byte(contexto))
	if err != nil {
		return nil, errors.New("não foi possível decifrar o conteúdo")
	}
	return texto, nil
}

// Recifrar abre o texto com a chave que o cifrou e o cifra de novo com a atual, no mesmo contexto. Se já está na atual, devolve o
// mesmo texto e mudou=false (idempotente). Nunca altera o original.
func (c *Cofre) Recifrar(cifrado []byte, contexto string) (novo []byte, mudou bool, err error) {
	if c == nil {
		return nil, false, ErrNaoConfigurado
	}
	if id, ok := IDDe(cifrado); ok && id == c.atual {
		if _, err := c.Decifrar(cifrado, contexto); err != nil { // confere que abre (contexto certo), mesmo sem regravar
			return nil, false, err
		}
		return cifrado, false, nil
	}
	texto, err := c.Decifrar(cifrado, contexto)
	if err != nil {
		return nil, false, err
	}
	novo, err = c.Cifrar(texto, contexto)
	return novo, err == nil, err
}

// Derivar devolve um cofre com uma subchave própria (HKDF-SHA256 da chave mestra, com o rótulo como contexto): o segredo de um
// uso (ex.: "nitrous-2fa") não abre o de outro, e cada um pode girar a sua sem mexer nos demais. Cada chave do anel dá a sua
// subchave, com o mesmo id: o que foi cifrado antes da rotação continua abrindo.
func (c *Cofre) Derivar(rotulo string) (*Cofre, error) {
	if c == nil {
		return nil, ErrNaoConfigurado
	}
	chaves := make(map[byte][]byte, len(c.anel))
	for _, id := range slices.Sorted(maps.Keys(c.anel)) { // ordem fixa: o erro é sempre o da menor chave (ROB-80)
		sub, err := Subchave(c.anel[id].bruta, rotulo)
		if err != nil {
			return nil, err
		}
		chaves[id] = sub
	}
	d, err := NovoAnel(c.atual, chaves)
	if err != nil {
		return nil, err
	}
	d.legado = c.legado
	return d, nil
}

// Subchave deriva 32 bytes (HKDF-SHA256) de um segredo mestre para um uso, identificado pelo rótulo. Usos diferentes dão chaves
// sem relação entre si; é a mesma derivação do Derivar, para quem precisa só dos bytes (por exemplo, assinar tokens).
func Subchave(mestre []byte, rotulo string) ([]byte, error) {
	k := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, mestre, nil, []byte(rotulo)), k); err != nil {
		return nil, err
	}
	return k, nil
}

func hmacDe(chave []byte, texto string) []byte {
	return HMAC(chave, []byte(texto))
}

// assinador é o Assinador desta chave do anel: a subchave, e a chave direto como antiga enquanto a janela do cofre estiver ligada.
func (c *Cofre) assinador(k *chave) *Assinador {
	return &Assinador{nova: k.assin, antiga: k.bruta, legado: c.legado}
}

// Assinar devolve o HMAC-SHA256 do texto com uma subchave (HKDF, rótulo próprio) da chave atual do cofre: um valor que só quem tem
// a chave calcula e que não precisa ficar guardado (por exemplo, o segredo do endereço que um banco chama).
func (c *Cofre) Assinar(texto string) []byte {
	return hmacDe(c.anel[c.atual].assin, texto)
}

// ConferirAssinatura diz se a assinatura vale para o texto com alguma chave do anel (assim, o endereço assinado antes da rotação
// continua valendo). Com a janela de compatibilidade ligada (NITROUS_ASSINATURA_LEGADA), aceita também a assinatura antiga, que
// usava a chave direto, sem subchave.
func (c *Cofre) ConferirAssinatura(texto string, assinatura []byte) bool {
	if c == nil {
		return false
	}
	ok := false
	mac := func(chave []byte) []byte { return hmacDe(chave, texto) }
	for _, k := range c.anel { // sem parar no primeiro acerto: o tempo não diz qual chave valeu
		if c.assinador(k).Confere(mac, assinatura) {
			ok = true
		}
	}
	return ok
}

// partesSensiveis são trechos que, num nome de coluna, de tabela ou de campo, denunciam um segredo: senha, chave, token, certificado.
// Quem monta um arquivo para fora do sistema (a exportação de todos os dados da empresa, EXP-01) confere os nomes por aqui antes de
// escrever qualquer coisa.
var partesSensiveis = []string{"senha", "password", "passwd", "segredo", "secret", "token", "api_key", "apikey", "chave_api", "chaves_api", "certificado",
	"credencia", "cifrad", "refresh", "private", "privada", "totp", "recuperacao", "codigo_gerente", "bearer", "webhook_url", "app_key", "access_key", "certificate", "encrypted", "cipher", "hmac", "auth", "assinad", "signature", "cvv", "cartao"}

// palavrasSensiveis só valem como palavra inteira (separada por _ ou pontuação), para não pegar «descricao», «hashtag» e afins.
var palavrasSensiveis = []string{"csc", "pfx", "hash", "2fa", "salt", "jwt", "pin", "otp", "iv", "nonce", "key"}

// Sensivel diz se o nome (coluna, tabela, expressão SQL ou campo) parece guardar um segredo que nunca pode sair da empresa.
func Sensivel(nome string) bool {
	n := strings.ToLower(nome)
	for _, p := range partesSensiveis {
		if strings.Contains(n, p) {
			return true
		}
	}
	palavras := strings.FieldsFunc(n, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	for _, w := range palavras {
		for _, s := range palavrasSensiveis {
			if w == s {
				return true
			}
		}
	}
	return false
}
