package storage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/token"
)

// S3 guarda os arquivos num bucket compatível com S3 (Cloudflare R2, MinIO). Cliente próprio e mínimo, com assinatura V4,
// endereço por caminho (endpoint/bucket/chave) e a política de rede de platform/rede: o endpoint configurado é o único destino
// e endereço interno é recusado (PermitirLocal só em dev e teste). O download continua passando pela API autenticada por empresa:
// nunca há link público do bucket.
type S3 struct {
	endpoint *url.URL
	bucket   string
	prefixo  string // "" ou "p/" (sempre com a barra final)
	regiao   string
	acesso   string
	segredo  string
	cli      *http.Client
	// TamanhoParte é o tamanho de cada parte do envio em partes (PutStream). O R2 exige partes iguais, exceto a última, com
	// no mínimo 5 MiB. Padrão: 8 MiB. Arquivo menor que uma parte vai numa só requisição.
	TamanhoParte int
	agora        func() time.Time
	espera       time.Duration // espera antes da 2ª tentativa (dobra a cada uma); padrão 300 ms
}

// ConfigS3 é o que S3 precisa. As chaves não aparecem em log nem em erro.
type ConfigS3 struct {
	Endpoint      string // https://<conta>.r2.cloudflarestorage.com (http só com PermitirLocal)
	Bucket        string
	Regiao        string // padrão "auto" (R2)
	Prefixo       string // opcional: pasta dentro do bucket (ex.: "uploads")
	AccessKeyID   string
	SecretKey     string
	PermitirLocal bool // MinIO local em dev e teste
}

// ErroS3 é a resposta de erro do servidor, sem corpo nem cabeçalhos (nada que possa carregar segredo).
type ErroS3 struct {
	Status int
	Codigo string
}

func (e *ErroS3) Error() string {
	if e.Codigo != "" {
		return fmt.Sprintf("armazenamento S3: %s (HTTP %d)", e.Codigo, e.Status)
	}
	return fmt.Sprintf("armazenamento S3: HTTP %d", e.Status)
}

// ErrAcessoNegado: as chaves do bucket foram recusadas (403).
var ErrAcessoNegado = errors.New("armazenamento S3: acesso negado")

// NovoS3 valida a configuração e monta o cliente.
func NovoS3(c ConfigS3) (*S3, error) {
	u, motivo := rede.ValidarURL(strings.TrimSpace(c.Endpoint), rede.Regras{ExigeHost: true})
	if motivo != rede.URLOk {
		return nil, errors.New("armazenamento S3: endpoint inválido")
	}
	if rede.EhHTTP(u) && !c.PermitirLocal {
		return nil, errors.New("armazenamento S3: o endpoint precisa ser https")
	}
	u.Path, u.RawQuery, u.Fragment, u.User = "", "", "", nil
	if c.Bucket == "" || strings.ContainsAny(c.Bucket, "/ ") {
		return nil, errors.New("armazenamento S3: bucket inválido")
	}
	if c.AccessKeyID == "" || c.SecretKey == "" {
		return nil, errors.New("armazenamento S3: chaves não informadas")
	}
	pref := strings.Trim(c.Prefixo, "/")
	if pref != "" {
		if err := ValidarChave(pref); err != nil {
			return nil, errors.New("armazenamento S3: prefixo inválido")
		}
		pref += "/"
	}
	reg := c.Regiao
	if reg == "" {
		reg = "auto"
	}
	pol := rede.Politica{PermitirLocal: c.PermitirLocal}
	return &S3{
		endpoint: u, bucket: c.Bucket, prefixo: pref, regiao: reg, acesso: c.AccessKeyID, segredo: c.SecretKey,
		cli: clienteSemLimiteTotal(pol), TamanhoParte: 8 << 20, agora: time.Now, espera: 300 * time.Millisecond,
	}, nil
}

// clienteSemLimiteTotal: sem Timeout total (cortaria um arquivo grande no meio); o limite fica no tempo de resposta
// (cabeçalhos), no handshake e no contexto de quem chama. TODO(TD-01): reutilizar conexões (keep-alive) com o
// `rede.Politica.Reutilizar` assim que o ramo TD-01 estiver na main; hoje cada requisição abre uma conexão.
func clienteSemLimiteTotal(p rede.Politica) *http.Client {
	c := p.Cliente(time.Minute)
	c.Timeout = 0
	return c
}

// String e GoString não revelam chaves se alguém imprimir o armazenamento.
func (s *S3) String() string { return "s3://" + s.bucket + "/" + s.prefixo }

// GoString evita que %#v mostre os campos.
func (s *S3) GoString() string { return s.String() }

// LerCredenciais lê as chaves de um arquivo de ambiente (AWS_ACCESS_KEY_ID=..., AWS_SECRET_ACCESS_KEY=..., o mesmo formato do
// backup) e recusa arquivo legível por grupo ou outros: as chaves nunca vão por variável de ambiente ou linha de comando.
func LerCredenciais(caminho string) (acesso, segredo string, err error) {
	f, err := os.Open(caminho)
	if err != nil {
		return "", "", errors.New("armazenamento S3: arquivo de chaves não pôde ser aberto")
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", "", errors.New("armazenamento S3: arquivo de chaves não pôde ser lido")
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "", "", errors.New("armazenamento S3: o arquivo de chaves precisa ter permissão 600")
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "AWS_ACCESS_KEY_ID":
			acesso = v
		case "AWS_SECRET_ACCESS_KEY":
			segredo = v
		}
	}
	if acesso == "" || segredo == "" {
		return "", "", errors.New("armazenamento S3: o arquivo de chaves precisa de AWS_ACCESS_KEY_ID e AWS_SECRET_ACCESS_KEY")
	}
	return acesso, segredo, nil
}

// Meta é o que o bucket sabe de um objeto.
type Meta struct {
	Tamanho int64
	SHA256  string // gravado no envio (x-amz-meta-sha256); vazio se o objeto veio de outro lugar
}

const metaSHA = "X-Amz-Meta-Sha256"

func (s *S3) novaReq(ctx context.Context, metodo, key string, consulta url.Values, corpo io.Reader, tamanho int64, hash string) (*http.Request, error) {
	if err := ValidarChave(key); err != nil {
		return nil, err
	}
	caminho := "/" + s.bucket + "/" + s.prefixo + key
	u := *s.endpoint
	u.Path = caminho
	u.RawPath = uriEncode(caminho, true)
	u.RawQuery = consulta.Encode()
	req, err := http.NewRequestWithContext(ctx, metodo, u.String(), corpo)
	if err != nil {
		return nil, err
	}
	if corpo != nil {
		req.ContentLength = tamanho
	}
	req.Header.Set("x-amz-content-sha256", hash)
	return req, nil
}

func (s *S3) fazer(req *http.Request, hash string) (*http.Response, error) {
	assinar(req, s.acesso, s.segredo, s.regiao, hash, s.agora())
	resp, err := s.cli.Do(req)
	if err != nil {
		// o erro do net/http traz a URL, nunca cabeçalhos; ainda assim não repassamos o texto bruto
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, &erroTransporte{err}
	}
	return resp, nil
}

func erroDe(resp *http.Response) error {
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		b, _ := rede.LerCorpo(resp.Body, 64<<10) // corpo grande demais = sem mensagem do servidor; o status decide
		if bytes.Contains(b, []byte("NoSuchBucket")) {
			return &ErroS3{Status: 404, Codigo: "NoSuchBucket"}
		}
		return fmt.Errorf("armazenamento S3: arquivo não encontrado: %w", os.ErrNotExist)
	}
	var e struct {
		Code string `xml:"Code"`
	}
	b, _ := rede.LerCorpo(resp.Body, 64<<10) // corpo grande demais = sem mensagem do servidor; o status decide
	_ = xml.Unmarshal(b, &e)
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		// RequestTimeTooSkewed, SignatureDoesNotMatch, AccessDenied...: o código ajuda a achar a causa e não tem segredo.
		return fmt.Errorf("%w (%s)", ErrAcessoNegado, e.Code)
	}
	return &ErroS3{Status: resp.StatusCode, Codigo: e.Code}
}

// tentativas é o total de tentativas de cada chamada (a 1ª e as repetições) e tempoPorChamada o teto de cada tentativa com corpo
// limitado (tudo menos o download em fluxo, que só obedece ao contexto de quem chama).
const tentativas = 3

var tempoPorChamada = 5 * time.Minute

// erroTransporte é a falha de conexão, de TLS ou de tempo (nunca há cabeçalho nem URL nele): vale repetir.
type erroTransporte struct{ err error }

func (e *erroTransporte) Error() string { return "armazenamento S3: " + e.err.Error() }
func (e *erroTransporte) Unwrap() error { return e.err }

// repetivel diz se vale tentar de novo: conexão que caiu, 429, 5xx (menos 501) e o RequestTimeout do S3. 4xx e acesso negado não.
func repetivel(err error) bool {
	var t *erroTransporte
	if errors.As(err, &t) {
		return true
	}
	var e *ErroS3
	if errors.As(err, &e) {
		return e.Status == http.StatusTooManyRequests || (e.Status >= 500 && e.Status != http.StatusNotImplemented) || e.Codigo == "RequestTimeout"
	}
	return false
}

// corpoComCancel solta o contexto da tentativa quando quem chama fecha o corpo da resposta.
type corpoComCancel struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c corpoComCancel) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

// simples faz a chamada, repetindo (com a assinatura refeita) o que for passageiro. O corpo é sempre um []byte, então reenviar é seguro;
// PUT, DELETE e GET são idempotentes, e um initiate repetido só deixa um envio órfão que o abort da falha final não alcança (o
// lifecycle do bucket limpa partes incompletas).
func (s *S3) simples(ctx context.Context, metodo, key string, consulta url.Values, corpo []byte, hash string, cab map[string]string) (*http.Response, error) {
	for t := 1; ; t++ {
		resp, err := s.tentar(ctx, metodo, key, consulta, corpo, hash, cab)
		if err == nil {
			return resp, nil
		}
		if t >= tentativas || ctx.Err() != nil || !repetivel(err) {
			return nil, err
		}
		if espera.Dormir(ctx, s.espera<<(t-1)) != nil {
			return nil, err
		}
	}
}

func (s *S3) tentar(ctx context.Context, metodo, key string, consulta url.Values, corpo []byte, hash string, cab map[string]string) (*http.Response, error) {
	cancel := context.CancelFunc(func() {})
	if metodo != http.MethodGet {
		ctx, cancel = context.WithTimeout(ctx, tempoPorChamada)
	}
	var rd io.Reader
	if corpo != nil {
		rd = bytes.NewReader(corpo)
	}
	req, err := s.novaReq(ctx, metodo, key, consulta, rd, int64(len(corpo)), hash)
	if err != nil {
		cancel()
		return nil, err
	}
	for k, v := range cab {
		req.Header.Set(k, v)
	}
	resp, err := s.fazer(req, hash)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = corpoComCancel{resp.Body, cancel}
	if resp.StatusCode/100 != 2 {
		return nil, erroDe(resp)
	}
	return resp, nil
}

func fechar(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
}

// Put grava o objeto inteiro (o servidor confere o SHA-256 do corpo).
func (s *S3) Put(ctx context.Context, key string, data []byte) error {
	h := token.HashHexDe(data)
	resp, err := s.simples(ctx, http.MethodPut, key, nil, data, h, map[string]string{metaSHA: h})
	if err != nil {
		return err
	}
	fechar(resp)
	return nil
}

// Get lê o objeto inteiro. Objeto inexistente devolve um erro que satisfaz errors.Is(err, os.ErrNotExist).
func (s *S3) Get(ctx context.Context, key string) ([]byte, error) {
	rc, err := s.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// Open abre o objeto para leitura em fluxo.
func (s *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	resp, err := s.simples(ctx, http.MethodGet, key, nil, nil, emptySHA, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// Delete apaga o objeto; apagar o que não existe não é erro (S3 e R2 respondem 204).
func (s *S3) Delete(ctx context.Context, key string) error {
	resp, err := s.simples(ctx, http.MethodDelete, key, nil, nil, emptySHA, nil)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	fechar(resp)
	return nil
}

// Head devolve tamanho e SHA-256 gravado, ou um erro que satisfaz os.ErrNotExist.
func (s *S3) Head(ctx context.Context, key string) (Meta, error) {
	resp, err := s.simples(ctx, http.MethodHead, key, nil, nil, emptySHA, nil)
	if err != nil {
		return Meta{}, err
	}
	defer fechar(resp)
	return Meta{Tamanho: resp.ContentLength, SHA256: resp.Header.Get(metaSHA)}, nil
}

// maxPartes é o limite do S3 e do R2 para um envio em partes.
var maxPartes = 10000

var emptySHA = token.HashHexDe(nil)

// PutStream grava de um leitor sem carregar o arquivo inteiro: uma parte de cada vez (TamanhoParte) na memória. Cabendo numa
// parte, vai numa só requisição.
func (s *S3) PutStream(ctx context.Context, key string, r io.Reader) error {
	return s.PutStreamSHA(ctx, key, r, "")
}

// PutStreamSHA é o PutStream que grava o SHA-256 do conteúdo (hex) como metadado, para a cópia conferir depois sem baixar.
// Quem passa o hash responde por ele: a cópia o calcula do arquivo de origem.
func (s *S3) PutStreamSHA(ctx context.Context, key string, r io.Reader, sha string) error {
	if err := ValidarChave(key); err != nil {
		return err
	}
	tp := s.TamanhoParte
	if tp < 1 {
		tp = 8 << 20
	}
	buf := make([]byte, tp)
	n, err := io.ReadFull(r, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		corpo := buf[:n]
		h := token.HashHexDe(corpo)
		if sha == "" {
			sha = h
		}
		resp, err := s.simples(ctx, http.MethodPut, key, nil, corpo, h, map[string]string{metaSHA: sha})
		if err != nil {
			return err
		}
		fechar(resp)
		return nil
	}
	if err != nil {
		return err
	}
	return s.multiparte(ctx, key, r, buf, sha)
}

func (s *S3) multiparte(ctx context.Context, key string, r io.Reader, buf []byte, sha string) (erro error) {
	cab := map[string]string{}
	if sha != "" {
		cab[metaSHA] = sha
	}
	resp, err := s.simples(ctx, http.MethodPost, key, url.Values{"uploads": {""}}, nil, emptySHA, cab)
	if err != nil {
		return err
	}
	var ini struct {
		UploadID string `xml:"UploadId"`
	}
	corpo, err := rede.LerCorpo(resp.Body, 1<<20)
	if err == nil {
		err = xml.Unmarshal(corpo, &ini)
	}
	fechar(resp)
	if err != nil || ini.UploadID == "" {
		return errors.New("armazenamento S3: resposta inválida ao iniciar o envio em partes")
	}
	defer func() {
		if erro != nil {
			// limpa as partes já enviadas, mesmo com o contexto cancelado
			actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			if r, e := s.simples(actx, http.MethodDelete, key, url.Values{"uploadId": {ini.UploadID}}, nil, emptySHA, nil); e == nil {
				fechar(r)
			}
		}
	}()

	type parte struct {
		N    int
		ETag string
	}
	var partes []parte
	n := len(buf) // a primeira parte já está lida e cheia
	for num := 1; ; num++ {
		if num > maxPartes {
			return fmt.Errorf("armazenamento S3: o arquivo passa de %d partes de %d bytes; aumente o tamanho da parte", maxPartes, len(buf))
		}
		resp, err := s.simples(ctx, http.MethodPut, key, url.Values{"partNumber": {strconv.Itoa(num)}, "uploadId": {ini.UploadID}}, buf[:n], token.HashHexDe(buf[:n]), nil)
		if err != nil {
			return err
		}
		partes = append(partes, parte{num, resp.Header.Get("ETag")})
		fechar(resp)
		if n < len(buf) {
			break // era a última parte, menor que as outras
		}
		n, err = io.ReadFull(r, buf)
		if err == io.EOF {
			break // o arquivo terminou exatamente no fim da parte anterior
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return err
		}
	}
	var x bytes.Buffer
	x.WriteString("<CompleteMultipartUpload>")
	for _, p := range partes {
		fmt.Fprintf(&x, "<Part><PartNumber>%d</PartNumber><ETag>%s</ETag></Part>", p.N, xmlEsc(p.ETag))
	}
	x.WriteString("</CompleteMultipartUpload>")
	resp, err = s.simples(ctx, http.MethodPost, key, url.Values{"uploadId": {ini.UploadID}}, x.Bytes(), token.HashHexDe(x.Bytes()), nil)
	if err != nil {
		return err
	}
	// o S3 pode responder 200 com <Error> no corpo
	b, _ := rede.LerCorpo(resp.Body, 1<<20)
	resp.Body.Close()
	if bytes.Contains(b, []byte("<Error>")) {
		return errors.New("armazenamento S3: o servidor recusou concluir o envio em partes")
	}
	return nil
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// SHA256Reader calcula o SHA-256 (hex) de tudo o que passa pelo leitor, para conferir uma cópia.
func SHA256Reader(r io.Reader) (string, int64, error) { return token.HashHexLeitor(r) }
