package storage

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/token"
)

// s3Falso é um S3 em processo (path-style) para os testes: confere a assinatura V4 e o hash do corpo de cada requisição,
// e aceita PUT, GET, HEAD, DELETE e envio em partes.
type s3Falso struct {
	*httptest.Server
	mu         sync.Mutex
	objetos    map[string]*objFalso
	envios     map[string]*envioFalso
	acesso     string
	segredo    string
	regiao     string
	falhaParte int    // número da parte que responde 500 (0 = nunca)
	falha503   int    // as próximas N requisições respondem 503 SlowDown (repetíveis)
	chamadas   int    // total de requisições recebidas
	uriBruta   string // RequestURI da última requisição, como foi para o fio
	// observações
	maxCorpo int
	partes   int
}

type objFalso struct {
	dados []byte
	sha   string
}

type envioFalso struct {
	chave  string
	sha    string
	partes map[int][]byte
}

func novoS3Falso(t *testing.T) *s3Falso {
	f := &s3Falso{objetos: map[string]*objFalso{}, envios: map[string]*envioFalso{}, acesso: "AKTESTE", segredo: "segredo-de-teste", regiao: "auto"}
	f.Server = httptest.NewServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.Close)
	return f
}

func (f *s3Falso) config(bucket string) ConfigS3 {
	return ConfigS3{Endpoint: f.URL, Bucket: bucket, AccessKeyID: f.acesso, SecretKey: f.segredo, PermitirLocal: true}
}

func (f *s3Falso) conferirAssinatura(r *http.Request, hash string) bool {
	auth := r.Header.Get("Authorization")
	i := strings.Index(auth, "Credential=")
	if i < 0 {
		return false
	}
	cred := strings.SplitN(auth[i+len("Credential="):], ",", 2)[0]
	if strings.SplitN(cred, "/", 2)[0] != f.acesso {
		return false
	}
	agora, err := time.Parse("20060102T150405Z", r.Header.Get("x-amz-date"))
	if err != nil {
		return false
	}
	clone := r.Clone(r.Context())
	clone.URL.Host = r.Host
	clone.Header.Del("Authorization")
	assinar(clone, f.acesso, f.segredo, f.regiao, hash, agora)
	return clone.Header.Get("Authorization") == auth
}

func erroXML(w http.ResponseWriter, status int, codigo string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<?xml version="1.0"?><Error><Code>`+codigo+`</Code></Error>`)
}

func (f *s3Falso) servir(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chamadas++
	f.uriBruta = r.RequestURI
	if f.falha503 > 0 {
		f.falha503--
		erroXML(w, 503, "SlowDown")
		return
	}
	hash := r.Header.Get("x-amz-content-sha256")
	if !f.conferirAssinatura(r, hash) {
		erroXML(w, 403, "SignatureDoesNotMatch")
		return
	}
	corpo, _ := io.ReadAll(r.Body)
	if len(corpo) > f.maxCorpo {
		f.maxCorpo = len(corpo)
	}
	if token.HashHexDe(corpo) != hash {
		erroXML(w, 400, "XAmzContentSHA256Mismatch")
		return
	}
	caminho := r.URL.Path // /bucket/chave
	q := r.URL.Query()
	switch {
	case r.Method == "POST" && q.Has("uploads"):
		id := hex.EncodeToString(rnd(8))
		f.envios[id] = &envioFalso{chave: caminho, sha: r.Header.Get(metaSHA), partes: map[int][]byte{}}
		_, _ = io.WriteString(w, `<InitiateMultipartUploadResult><UploadId>`+id+`</UploadId></InitiateMultipartUploadResult>`)
	case r.Method == "PUT" && q.Has("uploadId"):
		e := f.envios[q.Get("uploadId")]
		n, _ := strconv.Atoi(q.Get("partNumber"))
		if e == nil || n < 1 {
			erroXML(w, 404, "NoSuchUpload")
			return
		}
		f.partes++
		if n == f.falhaParte {
			erroXML(w, 500, "InternalError")
			return
		}
		e.partes[n] = corpo
		w.Header().Set("ETag", `"p`+strconv.Itoa(n)+`"`)
	case r.Method == "POST" && q.Has("uploadId"):
		e := f.envios[q.Get("uploadId")]
		var x struct {
			Parts []struct {
				N    int    `xml:"PartNumber"`
				ETag string `xml:"ETag"`
			} `xml:"Part"`
		}
		if e == nil || xml.Unmarshal(corpo, &x) != nil {
			erroXML(w, 400, "MalformedXML")
			return
		}
		var todo []byte
		ult := 0
		for _, p := range x.Parts {
			if p.N <= ult || e.partes[p.N] == nil || p.ETag != `"p`+strconv.Itoa(p.N)+`"` {
				erroXML(w, 400, "InvalidPart")
				return
			}
			ult = p.N
			todo = append(todo, e.partes[p.N]...)
		}
		f.objetos[e.chave] = &objFalso{dados: todo, sha: e.sha}
		delete(f.envios, q.Get("uploadId"))
		_, _ = io.WriteString(w, `<CompleteMultipartUploadResult><Key>x</Key></CompleteMultipartUploadResult>`)
	case r.Method == "DELETE" && q.Has("uploadId"):
		delete(f.envios, q.Get("uploadId"))
		w.WriteHeader(204)
	case r.Method == "PUT":
		f.objetos[caminho] = &objFalso{dados: corpo, sha: r.Header.Get(metaSHA)}
	case r.Method == "GET" || r.Method == "HEAD":
		o := f.objetos[caminho]
		if o == nil {
			erroXML(w, 404, "NoSuchKey")
			return
		}
		if o.sha != "" {
			w.Header().Set(metaSHA, o.sha)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(o.dados)))
		if r.Method == "GET" {
			_, _ = w.Write(o.dados)
		}
	case r.Method == "DELETE":
		delete(f.objetos, caminho)
		w.WriteHeader(204)
	default:
		erroXML(w, 405, "MethodNotAllowed")
	}
}

func (f *s3Falso) chaves() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ks []string
	for k := range f.objetos {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func rnd(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
