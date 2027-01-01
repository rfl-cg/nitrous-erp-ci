package pacote

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/storage"
)

type envioFalso struct{ enviados []pmail.Msg }

func (e *envioFalso) Enviar(_ context.Context, m pmail.Msg) error {
	e.enviados = append(e.enviados, m)
	return nil
}
func (e *envioFalso) Ativo() bool { return true }

// armazenamentoMem guarda tudo na memória e não implementa storage.Streamer: o service cai em Put e Get.
type armazenamentoMem map[string][]byte

func (a armazenamentoMem) Put(_ context.Context, k string, d []byte) error { a[k] = d; return nil }
func (a armazenamentoMem) Get(_ context.Context, k string) ([]byte, error) {
	d, ok := a[k]
	if !ok {
		return nil, os.ErrNotExist
	}
	return d, nil
}
func (a armazenamentoMem) Delete(_ context.Context, k string) error { delete(a, k); return nil }

func chamarMandar(s *Service, envio pmail.Sender, chave string, bytes int64) error {
	var expira *time.Time
	var versao int
	return s.mandar(context.Background(), envio, uuid.New(), "contador@nitrous.test", "", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		"Loja Teste", "pacote.zip", chave, "da loja Teste", bytes, 1, 0, &expira, &versao)
}

// ROB-70: o ZIP guardado cresceu depois de gravado (registro diz «cabe no anexo», o arquivo não cabe): a pessoa lê uma frase
// do pacote, não a de «resposta passou do tamanho máximo», e nenhum e-mail sai.
func TestMandarZipGuardadoMaiorQueOLimite(t *testing.T) {
	st := armazenamentoMem{"pacotes/grande.zip": make([]byte, LimiteAnexo+1<<20)}
	envio := &envioFalso{}
	s := New(nil, st, envio, "segredo-de-teste-com-mais-de-32-caracteres", "https://api.nitrous.test")

	err := chamarMandar(s, envio, "pacotes/grande.zip", 1024)
	if err == nil {
		t.Fatal("ZIP guardado acima do limite deveria falhar")
	}
	const esperada = "o arquivo ZIP armazenado excedeu 20 MB e não pode ser anexado; gere o pacote novamente para enviar por link"
	if err.Error() != esperada {
		t.Fatalf("frase = %q, esperada %q", err.Error(), esperada)
	}
	if strings.Contains(err.Error(), "resposta") {
		t.Fatalf("frase de rede não pode aparecer: %q", err.Error())
	}
	if len(envio.enviados) != 0 {
		t.Fatalf("nenhum e-mail deveria sair, saíram %d", len(envio.enviados))
	}
}

// Pacote normal: o ZIP pequeno segue em anexo, sem mudança.
func TestMandarZipPequenoSegueEmAnexo(t *testing.T) {
	st := armazenamentoMem{"pacotes/ok.zip": []byte("PK-zip-pequeno")}
	envio := &envioFalso{}
	s := New(nil, st, envio, "segredo-de-teste-com-mais-de-32-caracteres", "https://api.nitrous.test")

	if err := chamarMandar(s, envio, "pacotes/ok.zip", 14); err != nil {
		t.Fatalf("pacote normal: %v", err)
	}
	if len(envio.enviados) != 1 || len(envio.enviados[0].Anexos) != 1 || string(envio.enviados[0].Anexos[0].Dados) != "PK-zip-pequeno" {
		t.Fatalf("anexo esperado em 1 e-mail, veio %+v", envio.enviados)
	}
}

// Arquivo sumido continua com a frase de sempre.
func TestMandarZipSumidoMantemFrase(t *testing.T) {
	envio := &envioFalso{}
	s := New(nil, armazenamentoMem{}, envio, "segredo-de-teste-com-mais-de-32-caracteres", "https://api.nitrous.test")
	err := chamarMandar(s, envio, "pacotes/sumiu.zip", 10)
	if err == nil || err.Error() != "o arquivo do pacote não está mais armazenado" {
		t.Fatalf("erro = %v", err)
	}
}

var _ storage.Storage = armazenamentoMem(nil)
