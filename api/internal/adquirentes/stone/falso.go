package stone

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"nitrous/api/internal/platform/br"
)

// reArquivoFalso confere o «codigo/aaaammdd» do cadastro de arquivo (POST /_arquivo/...).
var reArquivoFalso = regexp.MustCompile(`^[0-9]+/[0-9]{8}$`)

// Falso é a Stone de mentira dos testes e do E2E (HTTP de verdade, sem rede): serve os arquivos de conciliação cadastrados por
// StoneCode e dia, conferindo a autenticação como a Stone confere (Basic com a chave, «x-user-type: client», StoneCode só com
// números, data aaaammdd), e devolve os mesmos códigos de erro da documentação (401, 403, 404, 400, 503). O arquivo vai
// compactado (gzip), como na API real, ou por redirecionamento 307 para um endereço de armazenamento, como no «cache» dela.
type Falso struct {
	mu          sync.Mutex
	Chave       string // chave aceita (Basic)
	arquivos    map[string][]byte
	cache       map[string][]byte // o que o 307 entrega
	Pedidos     []string          // «codigo/dia» pedidos, em ordem
	Falha       int               // se > 0, todo pedido de arquivo responde com este status (ex.: 503)
	Redireciona bool              // responde 307 para /armazenamento/{codigo}/{dia}
	Cabecalhos  []http.Header
}

func NovoFalso(chave string) *Falso {
	return &Falso{Chave: chave, arquivos: map[string][]byte{}, cache: map[string][]byte{}}
}

// Arquivo cadastra o XML de um StoneCode num dia (aaaammdd).
func (f *Falso) Arquivo(codigo, dia string, xml []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.arquivos[codigo+"/"+dia] = xml
}

func (f *Falso) PedidosFeitos() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Pedidos...)
}

func vazio(codigo, dia string) []byte {
	return []byte(`<Conciliation><Header><GenerationDateTime>` + dia + `050000</GenerationDateTime><StoneCode>` + codigo + `</StoneCode><LayoutVersion>2</LayoutVersion><FileId>0</FileId><ReferenceDate>` + dia + `</ReferenceDate></Header><FinancialTransactions/><FinancialEvents/><FinancialTransactionsAccounts/><FinancialEventAccounts/><Payments/><Trailer/></Conciliation>`)
}

func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Cabecalhos = append(f.Cabecalhos, r.Header.Clone())
	// só do falso (dev, CI e E2E): POST /_arquivo/{codigo}/{aaaammdd} cadastra o XML do dia, sem autenticação
	if rest, ok := strings.CutPrefix(strings.Trim(r.URL.Path, "/"), "_arquivo/"); ok && r.Method == http.MethodPost {
		b, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil || !reArquivoFalso.MatchString(rest) {
			http.Error(w, "inválido", http.StatusBadRequest)
			return
		}
		f.arquivos[rest] = b
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "método", http.StatusMethodNotAllowed)
		return
	}
	p := strings.Trim(r.URL.Path, "/")
	if rest, ok := strings.CutPrefix(p, "armazenamento/"); ok { // destino do 307: sem autenticação, como um link assinado
		if b, ok := f.cache[rest]; ok {
			enviar(w, b)
			return
		}
		http.NotFound(w, r)
		return
	}
	partes := strings.Split(p, "/")
	// v2/merchant/{codigo}/conciliation-file/{dia}
	if len(partes) != 5 || partes[0] != "v2" || partes[1] != "merchant" || partes[3] != "conciliation-file" {
		http.NotFound(w, r)
		return
	}
	user, senha, temBasic := r.BasicAuth()
	if !temBasic || user == "" || user != f.Chave || senha != "" || r.Header.Get("x-user-type") != "client" {
		http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	codigo, dia := partes[2], partes[4]
	if !br.SoDigitos(codigo) {
		http.NotFound(w, r)
		return
	}
	if !br.DigitosExatos(dia, 8) {
		http.Error(w, `{"message":"bad request"}`, http.StatusBadRequest)
		return
	}
	f.Pedidos = append(f.Pedidos, codigo+"/"+dia)
	if f.Falha > 0 {
		http.Error(w, `{"message":"falha"}`, f.Falha)
		return
	}
	b, ok := f.arquivos[codigo+"/"+dia]
	if !ok {
		// a chave não pertence ao StoneCode (nenhum arquivo nem vazio cadastrado para o código)
		conhecido := false
		for k := range f.arquivos {
			if strings.HasPrefix(k, codigo+"/") {
				conhecido = true
				break
			}
		}
		if !conhecido {
			http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
			return
		}
		b = vazio(codigo, dia)
	}
	if f.Redireciona {
		f.cache[codigo+"/"+dia] = b
		http.Redirect(w, r, "/armazenamento/"+codigo+"/"+dia, http.StatusTemporaryRedirect)
		return
	}
	enviar(w, b)
}

func enviar(w http.ResponseWriter, b []byte) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(http.StatusOK)
	w.Write(buf.Bytes())
}
