package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/rede"
)

// Uma suíte só de contrato, rodada contra o disco e contra o S3 (fake em processo): os dois têm de se comportar igual.
type armazenamento interface {
	Storage
	Streamer
}

func fabricas(t *testing.T) map[string]func() armazenamento {
	f := novoS3Falso(t)
	return map[string]func() armazenamento{
		"disk": func() armazenamento { return Disk{Dir: t.TempDir()} },
		"s3": func() armazenamento {
			s, err := NovoS3(f.config("bucket"))
			if err != nil {
				t.Fatal(err)
			}
			s.TamanhoParte = 5 << 20
			return s
		},
	}
}

func TestContrato(t *testing.T) {
	ctx := context.Background()
	for nome, novo := range fabricas(t) {
		t.Run(nome, func(t *testing.T) {
			s := novo()
			if err := s.Put(ctx, "emp-a/itens/1/foto", []byte("olá")); err != nil {
				t.Fatal(err)
			}
			if b, err := s.Get(ctx, "emp-a/itens/1/foto"); err != nil || string(b) != "olá" {
				t.Fatalf("get: %q %v", b, err)
			}
			// sobrescrever
			if err := s.Put(ctx, "emp-a/itens/1/foto", []byte("novo")); err != nil {
				t.Fatal(err)
			}
			if b, _ := s.Get(ctx, "emp-a/itens/1/foto"); string(b) != "novo" {
				t.Fatalf("sobrescrita: %q", b)
			}
			// nome com espaço e acento
			if err := s.Put(ctx, "emp-a/c/relatório de março.pdf", []byte("pdf")); err != nil {
				t.Fatal(err)
			}
			if b, err := s.Get(ctx, "emp-a/c/relatório de março.pdf"); err != nil || string(b) != "pdf" {
				t.Fatalf("nome especial: %q %v", b, err)
			}
			// inexistente
			if _, err := s.Get(ctx, "emp-a/nao-existe"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("esperava ErrNotExist, veio %v", err)
			}
			if _, err := s.Open(ctx, "emp-a/nao-existe"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("open: esperava ErrNotExist, veio %v", err)
			}
			// apagar
			if err := s.Delete(ctx, "emp-a/itens/1/foto"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(ctx, "emp-a/itens/1/foto"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("depois de apagar: %v", err)
			}
		})
	}
}

func TestContratoChavesInvalidas(t *testing.T) {
	ctx := context.Background()
	ruins := []string{"", "../x", "a/../b", "a/..", "/abs", "a//b", "a/./b", `a\b`, "a\x00b", "emp/.."}
	for nome, novo := range fabricas(t) {
		t.Run(nome, func(t *testing.T) {
			s := novo()
			for _, k := range ruins {
				if err := s.Put(ctx, k, []byte("x")); !errors.Is(err, ErrChaveInvalida) {
					t.Errorf("Put(%q): %v", k, err)
				}
				if _, err := s.Get(ctx, k); !errors.Is(err, ErrChaveInvalida) {
					t.Errorf("Get(%q): %v", k, err)
				}
				if err := s.Delete(ctx, k); !errors.Is(err, ErrChaveInvalida) {
					t.Errorf("Delete(%q): %v", k, err)
				}
				if err := s.PutStream(ctx, k, strings.NewReader("x")); !errors.Is(err, ErrChaveInvalida) {
					t.Errorf("PutStream(%q): %v", k, err)
				}
				if _, err := s.Open(ctx, k); !errors.Is(err, ErrChaveInvalida) {
					t.Errorf("Open(%q): %v", k, err)
				}
			}
			// Um ".." dentro do nome (não é segmento) é nome comum.
			if err := s.Put(ctx, "emp/a..b", []byte("ok")); err != nil {
				t.Errorf("a..b: %v", err)
			}
		})
	}
}

// Empresas diferentes ficam em chaves diferentes e não enxergam uma à outra; o prefixo do S3 também separa ambientes.
func TestContratoIsolamentoPorPrefixo(t *testing.T) {
	ctx := context.Background()
	for nome, novo := range fabricas(t) {
		t.Run(nome, func(t *testing.T) {
			s := novo()
			_ = s.Put(ctx, "emp-a/x", []byte("A"))
			_ = s.Put(ctx, "emp-b/x", []byte("B"))
			if b, _ := s.Get(ctx, "emp-a/x"); string(b) != "A" {
				t.Fatal("A")
			}
			if b, _ := s.Get(ctx, "emp-b/x"); string(b) != "B" {
				t.Fatal("B")
			}
			_ = s.Delete(ctx, "emp-a/x")
			if b, err := s.Get(ctx, "emp-b/x"); err != nil || string(b) != "B" {
				t.Fatalf("apagar A não pode tocar B: %q %v", b, err)
			}
			// Sair do prefixo por ".." é recusado (veja TestContratoChavesInvalidas); aqui, uma chave não vaza para a vizinha.
			if _, err := s.Get(ctx, "emp-a/../emp-b/x"); !errors.Is(err, ErrChaveInvalida) {
				t.Fatalf("escape: %v", err)
			}
		})
	}
}

func TestS3PrefixosSeparados(t *testing.T) {
	ctx := context.Background()
	f := novoS3Falso(t)
	c1, c2 := f.config("bucket"), f.config("bucket")
	c1.Prefixo, c2.Prefixo = "prod", "teste"
	s1, _ := NovoS3(c1)
	s2, _ := NovoS3(c2)
	_ = s1.Put(ctx, "emp/x", []byte("1"))
	if _, err := s2.Get(ctx, "emp/x"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prefixo diferente enxergou o objeto: %v", err)
	}
	if ks := f.chaves(); len(ks) != 1 || ks[0] != "/bucket/prod/emp/x" {
		t.Fatalf("chaves: %v", ks)
	}
}

func TestContratoFluxo(t *testing.T) {
	ctx := context.Background()
	const parte = 5 << 20
	tamanhos := []int{0, 1, parte - 1, parte, parte + 1, 2 * parte, 3*parte + 17}
	for nome, novo := range fabricas(t) {
		t.Run(nome, func(t *testing.T) {
			s := novo()
			for _, n := range tamanhos {
				dados := rnd(n)
				k := "emp/fluxo/" + strconv.Itoa(n)
				if err := s.PutStream(ctx, k, bytes.NewReader(dados)); err != nil {
					t.Fatalf("%d: %v", n, err)
				}
				rc, err := s.Open(ctx, k)
				if err != nil {
					t.Fatal(err)
				}
				got, _ := io.ReadAll(rc)
				rc.Close()
				if !bytes.Equal(got, dados) {
					t.Fatalf("%d bytes: conteúdo diferente", n)
				}
			}
		})
	}
}

// Um arquivo grande sobe em partes: nenhuma requisição leva mais que uma parte (o arquivo não é carregado inteiro).
func TestS3ArquivoGrandeEmPartes(t *testing.T) {
	ctx := context.Background()
	f := novoS3Falso(t)
	s, _ := NovoS3(f.config("bucket"))
	s.TamanhoParte = 5 << 20
	dados := rnd(42 << 20)
	if err := s.PutStream(ctx, "emp/grande", &soLeitor{bytes.NewReader(dados)}); err != nil {
		t.Fatal(err)
	}
	if f.partes != 9 {
		t.Fatalf("partes = %d, esperava 9", f.partes)
	}
	if f.maxCorpo > 5<<20 {
		t.Fatalf("uma requisição levou %d bytes; o limite é uma parte", f.maxCorpo)
	}
	got, err := s.Get(ctx, "emp/grande")
	if err != nil || !bytes.Equal(got, dados) {
		t.Fatalf("conteúdo diferente: %v", err)
	}
}

// soLeitor esconde o tamanho do leitor (como um arquivo enviado pela rede).
type soLeitor struct{ r io.Reader }

func (l *soLeitor) Read(p []byte) (int, error) { return l.r.Read(p) }

func TestS3FalhaNaParteAbortaOEnvio(t *testing.T) {
	f := novoS3Falso(t)
	s, _ := NovoS3(f.config("bucket"))
	s.TamanhoParte = 5 << 20
	f.falhaParte = 2
	s.espera = time.Millisecond
	err := s.PutStream(context.Background(), "emp/x", bytes.NewReader(rnd(12<<20)))
	var e *ErroS3
	if !errors.As(err, &e) || e.Status != 500 || e.Codigo != "InternalError" {
		t.Fatalf("erro: %v", err)
	}
	if len(f.envios) != 0 || len(f.chaves()) != 0 {
		t.Fatalf("envio não foi abortado: %d envios, objetos %v", len(f.envios), f.chaves())
	}
}

func TestS3ErrosMapeados(t *testing.T) {
	ctx := context.Background()
	f := novoS3Falso(t)
	c := f.config("bucket")
	c.SecretKey = "errada"
	s, _ := NovoS3(c)
	if err := s.Put(ctx, "emp/x", []byte("1")); !errors.Is(err, ErrAcessoNegado) {
		t.Fatalf("chave errada: %v", err)
	}
	if strings.Contains(s.String(), "errada") || strings.Contains(strings.ToLower(s.GoString()), "errada") {
		t.Fatal("o segredo apareceu na representação do armazenamento")
	}
	if _, err := s.Get(ctx, "emp/x"); errors.Is(err, os.ErrNotExist) {
		t.Fatalf("403 não é «não encontrado»: %v", err)
	}
}

func TestNovoS3Validacoes(t *testing.T) {
	ok := ConfigS3{Endpoint: "https://x.r2.cloudflarestorage.com", Bucket: "b", AccessKeyID: "a", SecretKey: "s"}
	if _, err := NovoS3(ok); err != nil {
		t.Fatal(err)
	}
	for nome, mut := range map[string]func(*ConfigS3){
		"http sem local": func(c *ConfigS3) { c.Endpoint = "http://x.example" },
		"sem host":       func(c *ConfigS3) { c.Endpoint = "https://" },
		"sem bucket":     func(c *ConfigS3) { c.Bucket = "" },
		"bucket com /":   func(c *ConfigS3) { c.Bucket = "a/b" },
		"sem chaves":     func(c *ConfigS3) { c.SecretKey = "" },
		"prefixo ..":     func(c *ConfigS3) { c.Prefixo = "a/../b" },
	} {
		c := ok
		mut(&c)
		if _, err := NovoS3(c); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
}

// Sem PermitirLocal o cliente recusa o endereço de loopback (SSRF): é a política de platform/rede.
func TestS3RecusaDestinoInterno(t *testing.T) {
	f := novoS3Falso(t)
	c := f.config("bucket")
	c.PermitirLocal = false
	c.Endpoint = f.URL // http://127.0.0.1:porta: recusado já na validação do esquema
	if _, err := NovoS3(c); err == nil {
		t.Fatal("http sem PermitirLocal devia ser recusado")
	}
	// https para loopback passa da validação, mas a conexão é barrada pela política.
	c.Endpoint = strings.Replace(f.URL, "http://", "https://", 1)
	s, err := NovoS3(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(context.Background(), "emp/x", []byte("1")); !errors.Is(err, rede.ErrDestinoInterno) {
		t.Fatalf("esperava ErrDestinoInterno, veio %v", err)
	}
}

func TestLerCredenciais(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "chaves")
	conteudo := "# comentário\nAWS_ACCESS_KEY_ID=abc\nAWS_SECRET_ACCESS_KEY=\"xyz\"\n"
	if err := os.WriteFile(p, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	a, s, err := LerCredenciais(p)
	if err != nil || a != "abc" || s != "xyz" {
		t.Fatalf("%q %q %v", a, s, err)
	}
	_ = os.Chmod(p, 0o640)
	if _, _, err := LerCredenciais(p); err == nil || !strings.Contains(err.Error(), "600") {
		t.Fatalf("arquivo legível por outros devia ser recusado: %v", err)
	}
	_ = os.Chmod(p, 0o600)
	_ = os.WriteFile(p, []byte("AWS_ACCESS_KEY_ID=abc\n"), 0o600)
	if _, _, err := LerCredenciais(p); err == nil {
		t.Fatal("faltando o segredo")
	}
	if _, _, err := LerCredenciais(filepath.Join(d, "nao-existe")); err == nil {
		t.Fatal("arquivo inexistente")
	}
}

// Vetor oficial da AWS («GET Bucket Lifecycle», exemplo da documentação do SigV4).
func TestSigV4VetorDaAWS(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/?lifecycle", nil)
	agora := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	assinar(req, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", emptySHA, agora)
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("assinatura:\n got %s\nwant %s", got, want)
	}
}

func TestCopiarDisco(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	grande := rnd(11 << 20)
	arq := map[string][]byte{"emp-a/itens/1/f1": []byte("um"), "emp-b/x/y": []byte("dois"), "emp-a/grande": grande, "emp-a/vazio": {}}
	for k, v := range arq {
		p := filepath.Join(dir, filepath.FromSlash(k))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, v, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "emp-a", ".envio-123"), []byte("lixo"), 0o644)

	f := novoS3Falso(t)
	s, _ := NovoS3(f.config("bucket"))
	s.TamanhoParte = 5 << 20

	sim, err := CopiarDisco(ctx, dir, s, OpcoesCopia{SoSimular: true})
	if err != nil || sim.Copiados != 4 || len(f.chaves()) != 0 {
		t.Fatalf("simulação: %+v %v %v", sim, err, f.chaves())
	}
	r, err := CopiarDisco(ctx, dir, s, OpcoesCopia{Verificar: true})
	if err != nil || r.Copiados != 4 || r.Falhas != 0 || r.Ignorados != 1 {
		t.Fatalf("1ª cópia: %+v %v", r, err)
	}
	for k, v := range arq {
		if b, err := s.Get(ctx, k); err != nil || !bytes.Equal(b, v) {
			t.Fatalf("%s: %v", k, err)
		}
	}
	// idempotente: nada novo para copiar
	r, err = CopiarDisco(ctx, dir, s, OpcoesCopia{})
	if err != nil || r.Copiados != 0 || r.Iguais != 4 {
		t.Fatalf("2ª cópia: %+v %v", r, err)
	}
	// arquivo alterado na origem: copia só ele; nada é apagado no bucket
	_ = os.WriteFile(filepath.Join(dir, "emp-b", "x", "y"), []byte("dois!"), 0o644)
	_ = os.Remove(filepath.Join(dir, "emp-a", "vazio"))
	r, _ = CopiarDisco(ctx, dir, s, OpcoesCopia{})
	if r.Copiados != 1 || r.Iguais != 2 {
		t.Fatalf("3ª cópia: %+v", r)
	}
	if b, _ := s.Get(ctx, "emp-b/x/y"); string(b) != "dois!" {
		t.Fatalf("atualização: %q", b)
	}
	if _, err := s.Get(ctx, "emp-a/vazio"); err != nil {
		t.Fatalf("a cópia nunca apaga no bucket: %v", err)
	}
}

func TestFromConfig(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	st, err := FromConfig(config.Config{UploadDir: d})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.(Disk); !ok {
		t.Fatalf("padrão deve ser disco: %T", st)
	}
	f := novoS3Falso(t)
	cred := filepath.Join(d, "chaves")
	_ = os.WriteFile(cred, []byte("AWS_ACCESS_KEY_ID="+f.acesso+"\nAWS_SECRET_ACCESS_KEY="+f.segredo+"\n"), 0o600)
	cfg := config.Config{Env: "test", StorageDriver: "s3", S3Endpoint: f.URL, S3Bucket: "bucket", S3CredenciaisArquivo: cred, S3PermitirLocal: true}
	st, err = FromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(ctx, "emp/a", []byte("1")); err != nil {
		t.Fatal(err)
	}
	// Em produção o endpoint local nunca é liberado, mesmo com a variável ligada.
	cfg.Env = "prod"
	cfg.S3Endpoint = strings.Replace(f.URL, "http://", "https://", 1)
	st, err = FromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(ctx, "emp/a", []byte("1")); !errors.Is(err, rede.ErrDestinoInterno) {
		t.Fatalf("produção devia barrar loopback: %v", err)
	}
	cfg.S3CredenciaisArquivo = filepath.Join(d, "nao-existe")
	if _, err := FromConfig(cfg); err == nil {
		t.Fatal("sem arquivo de chaves devia falhar")
	}
}

func TestS3LimiteDePartes(t *testing.T) {
	f := novoS3Falso(t)
	s, _ := NovoS3(f.config("bucket"))
	s.TamanhoParte = 1 << 10
	antes := maxPartes
	maxPartes = 3
	t.Cleanup(func() { maxPartes = antes })
	err := s.PutStream(context.Background(), "emp/x", bytes.NewReader(rnd(10<<10)))
	if err == nil || !strings.Contains(err.Error(), "partes") {
		t.Fatalf("esperava erro de limite de partes: %v", err)
	}
	if len(f.envios) != 0 {
		t.Fatal("envio não foi abortado")
	}
}

func TestS3AcessoNegadoTrazOCodigo(t *testing.T) {
	f := novoS3Falso(t)
	c := f.config("bucket")
	c.SecretKey = "errada"
	s, _ := NovoS3(c)
	err := s.Put(context.Background(), "emp/x", []byte("1"))
	if !errors.Is(err, ErrAcessoNegado) || !strings.Contains(err.Error(), "SignatureDoesNotMatch") {
		t.Fatalf("erro: %v", err)
	}
}

// Vetor oficial da AWS («GET Bucket (List Objects)»): consulta com dois parâmetros, na ordem certa.
func TestSigV4VetorDaAWSComConsulta(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/?prefix=J&max-keys=2", nil)
	agora := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	assinar(req, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", emptySHA, agora)
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("assinatura:\n got %s\nwant %s", got, want)
	}
}

// A chave que vai no fio é codificada uma vez só (S3), com tudo fora de A-Z a-z 0-9 - _ . ~ em %XX e a barra preservada.
func TestS3ChaveCodificadaNoFio(t *testing.T) {
	f := novoS3Falso(t)
	s, _ := NovoS3(f.config("bucket"))
	chave := "emp/a b+c~ç&=?#%.txt"
	if err := s.Put(context.Background(), chave, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if want := "/bucket/emp/a%20b%2Bc~%C3%A7%26%3D%3F%23%25.txt"; f.uriBruta != want {
		t.Fatalf("caminho no fio: %s, esperado %s", f.uriBruta, want)
	}
	if b, err := s.Get(context.Background(), chave); err != nil || string(b) != "x" {
		t.Fatalf("get: %q %v", b, err)
	}
}

// 503 e queda de conexão passam na repetição; 403 e 404 não são repetidos.
func TestS3RepeteErroPassageiro(t *testing.T) {
	ctx := context.Background()
	f := novoS3Falso(t)
	s, _ := NovoS3(f.config("bucket"))
	s.espera = time.Millisecond
	f.falha503 = 2
	if err := s.Put(ctx, "emp/r", []byte("ok")); err != nil {
		t.Fatalf("com 2 falhas passageiras deveria passar: %v", err)
	}
	if f.chamadas != 3 {
		t.Fatalf("chamadas: %d, esperado 3", f.chamadas)
	}
	f.falha503, f.chamadas = 5, 0
	var e *ErroS3
	if err := s.Put(ctx, "emp/r2", []byte("ok")); !errors.As(err, &e) || e.Status != 503 || f.chamadas != tentativas {
		t.Fatalf("esperava desistir após %d tentativas: %v (chamadas %d)", tentativas, err, f.chamadas)
	}
	f.falha503, f.chamadas = 0, 0
	if _, err := s.Get(ctx, "emp/nao-existe"); !errors.Is(err, os.ErrNotExist) || f.chamadas != 1 {
		t.Fatalf("404 não se repete: %v (chamadas %d)", err, f.chamadas)
	}
}
