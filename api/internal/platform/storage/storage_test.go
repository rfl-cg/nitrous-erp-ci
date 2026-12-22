package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/observ/observtest"
)

// chavesInvalidas saem de Dir (com «..», absolutas ou vazias): o Disk recusa, não reescreve a chave.
var chavesInvalidas = []string{"../../etc/passwd", "/abs/x", "a/../../b", "..", "../", "a/..", "./../x", "", ".", "/"}

func TestDiskChaveInvalidaDaErro(t *testing.T) {
	ctx := context.Background()
	raiz := t.TempDir()
	dir := filepath.Join(raiz, "dados")
	d := Disk{Dir: dir}
	for _, k := range chavesInvalidas {
		t.Run(k, func(t *testing.T) {
			if err := d.Put(ctx, k, []byte("oi")); !errors.Is(err, ErrChaveInvalida) {
				t.Errorf("Put: %v", err)
			}
			if _, err := d.Get(ctx, k); !errors.Is(err, ErrChaveInvalida) {
				t.Errorf("Get: %v", err)
			}
			if err := d.Delete(ctx, k); !errors.Is(err, ErrChaveInvalida) {
				t.Errorf("Delete: %v", err)
			}
			if err := d.PutStream(ctx, k, strings.NewReader("x")); !errors.Is(err, ErrChaveInvalida) {
				t.Errorf("PutStream: %v", err)
			}
			if rc, err := d.Open(ctx, k); !errors.Is(err, ErrChaveInvalida) {
				if rc != nil {
					_ = rc.Close()
				}
				t.Errorf("Open: %v", err)
			}
		})
	}
	// nada foi criado: nem Dir, nem arquivo fora dele
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Dir não devia ter sido criada: %v", err)
	}
	if es, _ := os.ReadDir(raiz); len(es) != 0 {
		t.Errorf("sobrou algo em %s: %v", raiz, es)
	}
}

func TestDiskMensagemDoErroDeChave(t *testing.T) {
	err := Disk{Dir: t.TempDir()}.Put(context.Background(), "../x", nil)
	if err == nil || err.Error() != "chave de armazenamento inválida" {
		t.Fatalf("mensagem inesperada: %v", err)
	}
}

func TestDiskChaveNormalGravaELe(t *testing.T) {
	ctx := context.Background()
	d := Disk{Dir: t.TempDir()}
	// a forma real: <tenant>/<entidade>/<id>/<id>, tudo UUID
	chave := "0190a1b2-0000-7000-8000-000000000001/clientes/0190a1b2-0000-7000-8000-000000000002/0190a1b2-0000-7000-8000-000000000003"
	if err := d.Put(ctx, chave, []byte("oi")); err != nil {
		t.Fatal(err)
	}
	got, err := d.Get(ctx, chave)
	if err != nil || string(got) != "oi" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := d.Delete(ctx, chave); err != nil {
		t.Fatal(err)
	}
}

func TestDiskPermissoesSoDoDono(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "dados")
	d := Disk{Dir: dir}
	perm := func(p string) os.FileMode {
		t.Helper()
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return st.Mode().Perm()
	}
	if err := d.Put(ctx, "t/e/id/arq", []byte("oi")); err != nil {
		t.Fatal(err)
	}
	if err := d.PutStream(ctx, "t/e/id/fluxo", strings.NewReader("oi")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"t/e/id/arq", "t/e/id/fluxo"} {
		if got := perm(filepath.Join(dir, filepath.FromSlash(p))); got != 0o600 {
			t.Errorf("%s: arquivo %o, esperava 600", p, got)
		}
	}
	for _, p := range []string{"", "t", "t/e", "t/e/id"} {
		if got := perm(filepath.Join(dir, filepath.FromSlash(p))); got != 0o700 {
			t.Errorf("%q: pasta %o, esperava 700", p, got)
		}
	}
	// o PutStream sobre uma chave que já existe continua 600
	if err := d.PutStream(ctx, "t/e/id/arq", strings.NewReader("novo")); err != nil {
		t.Fatal(err)
	}
	if got := perm(filepath.Join(dir, "t", "e", "id", "arq")); got != 0o600 {
		t.Errorf("depois de regravar: %o, esperava 600", got)
	}
}

// Arquivo e pasta já gravados no volume de produção (0644/0755) continuam lidos, regravados e apagados, sem chmod.
func TestDiskLeEArquivoEPastaAntigosMaisAbertos(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pasta := filepath.Join(dir, "t", "e")
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pasta, 0o755); err != nil { // o umask pode ter tirado bits
		t.Fatal(err)
	}
	antigo := filepath.Join(pasta, "velho")
	if err := os.WriteFile(antigo, []byte("antigo"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Disk{Dir: dir}
	if got, err := d.Get(ctx, "t/e/velho"); err != nil || string(got) != "antigo" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	rc, err := d.Open(ctx, "t/e/velho")
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	if err := d.Put(ctx, "t/e/novo", []byte("novo")); err != nil {
		t.Fatal(err)
	}
	if err := d.PutStream(ctx, "t/e/velho", strings.NewReader("regravado")); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Get(ctx, "t/e/velho"); string(got) != "regravado" {
		t.Fatalf("regravação: %q", got)
	}
	// a pasta antiga não foi mexida
	if st, _ := os.Stat(pasta); st.Mode().Perm() != 0o755 {
		t.Errorf("pasta antiga mudou: %o", st.Mode().Perm())
	}
	if err := d.Delete(ctx, "t/e/novo"); err != nil {
		t.Fatal(err)
	}
}

func TestDiskDeleteInexistente(t *testing.T) {
	err := Disk{Dir: t.TempDir()}.Delete(context.Background(), "nao/existe.txt")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("esperava erro de arquivo inexistente, veio %v", err)
	}
}

type leitorQueFalha struct {
	antes []byte
	lido  bool
}

func (l *leitorQueFalha) Read(p []byte) (int, error) {
	if !l.lido {
		l.lido = true
		return copy(p, l.antes), nil
	}
	return 0, errors.New("falha no meio")
}

func semEnvios(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(e.Name(), ".envio-") {
			t.Errorf("temporário sobrou: %s", p)
		}
		return nil
	})
}

func TestDiskPutStream(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := Disk{Dir: dir}

	if err := d.PutStream(ctx, "x/y.bin", strings.NewReader("novo")); err != nil {
		t.Fatal(err)
	}
	rc, err := d.Open(ctx, "x/y.bin")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "novo" {
		t.Fatalf("Open leu %q", b)
	}
	if st, _ := os.Stat(filepath.Join(dir, "x", "y.bin")); st == nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("permissão inesperada: %v", st)
	}
	semEnvios(t, dir)

	// falha no meio: a chave antiga continua e nenhum temporário sobra
	err = d.PutStream(ctx, "x/y.bin", &leitorQueFalha{antes: bytes.Repeat([]byte("z"), 10)})
	if err == nil {
		t.Fatal("esperava erro do leitor")
	}
	got, _ := d.Get(ctx, "x/y.bin")
	if string(got) != "novo" {
		t.Fatalf("chave antiga mudou: %q", got)
	}
	semEnvios(t, dir)

	// falha numa chave nova: nada é criado
	if err := d.PutStream(ctx, "x/outra.bin", &leitorQueFalha{antes: []byte("a")}); err == nil {
		t.Fatal("esperava erro")
	}
	if _, err := d.Get(ctx, "x/outra.bin"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("chave nova não devia existir: %v", err)
	}
	semEnvios(t, dir)

	// chave hostil é recusada e nada sai de Dir
	if err := d.PutStream(ctx, "../../fora", strings.NewReader("x")); !errors.Is(err, ErrChaveInvalida) {
		t.Fatalf("esperava ErrChaveInvalida, veio %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "fora")); err == nil {
		t.Fatal("PutStream gravou fora de Dir")
	}
}

// armazenamentoQueFalha devolve o erro dado em Delete e conta as chamadas.
type armazenamentoQueFalha struct {
	Disk
	err    error
	chaves []string
}

func (a *armazenamentoQueFalha) Delete(_ context.Context, key string) error {
	a.chaves = append(a.chaves, key)
	return a.err
}

func TestRemoverApagaOArquivo(t *testing.T) {
	ctx := context.Background()
	d := Disk{Dir: t.TempDir()}
	if err := d.Put(ctx, "a/b.txt", []byte("oi")); err != nil {
		t.Fatal(err)
	}
	Remover(ctx, d, "a/b.txt", "teste.remover")
	if _, err := d.Get(ctx, "a/b.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("o arquivo devia ter sumido: %v", err)
	}
}

func TestRemoverInexistenteNaoGeraFalha(t *testing.T) {
	o, fake := observtest.Abrir(t)
	ctx := o.Contexto(context.Background())
	Remover(ctx, Disk{Dir: t.TempDir()}, "nao/existe.txt", "teste.remover")
	if ev := fake.Eventos(); len(ev) != 0 {
		t.Fatalf("arquivo que já não existe não é falha: %d evento(s)", len(ev))
	}
}

func TestRemoverOutroErroRegistraAFalha(t *testing.T) {
	o, fake := observtest.Abrir(t)
	ctx := o.Contexto(context.Background())
	st := &armazenamentoQueFalha{err: errors.New("disco recusou")}
	Remover(ctx, st, "pacotes/x.zip", "teste.remover") // não pode entrar em pânico nem devolver nada ao usuário
	if len(st.chaves) != 1 || st.chaves[0] != "pacotes/x.zip" {
		t.Fatalf("Delete chamado com %v", st.chaves)
	}
	ev := fake.Eventos()
	if len(ev) != 1 {
		t.Fatalf("esperava 1 evento de falha, vieram %d", len(ev))
	}
	if strings.Contains(ev[0].Message, "conteúdo") {
		t.Fatalf("o evento não deve carregar conteúdo: %q", ev[0].Message)
	}
}

func TestRemoverSemChaveOuSemArmazenamentoNaoFazNada(t *testing.T) {
	ctx := context.Background()
	st := &armazenamentoQueFalha{err: errors.New("não devia ser chamado")}
	Remover(ctx, st, "", "teste.remover")
	if len(st.chaves) != 0 {
		t.Fatalf("chave vazia não deve chamar Delete: %v", st.chaves)
	}
	Remover(ctx, nil, "x", "teste.remover")
}
