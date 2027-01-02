package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/totp"
)

const (
	tetoTexto        = 2000
	validade         = 12 * time.Hour
	prazoConfirmacao = 30 * time.Minute // envio sem confirmação: quanto procurar a mensagem antes de declarar dúvida
	guardaConcluida  = 24 * time.Hour   // depois disso a ordem encerrada sai do estado (já venceu o prazo de 12 h)
	folgaRelogio     = time.Minute
	maxErros         = 5
	maxRecusas       = 5  // publicações recusadas em definitivo pela fila antes de parar de tentar
	folgaPassos      = 10 // 5 min: código de data mais adiante que isso não é consumido
	arquivoEstado    = "estado.json"
	arquivoTOTP      = "segredo-totp"
	arquivoToken     = "token-t3"
	arquivoEndereco  = "endereco-t3"
)

// Fases de uma ordem no arquivo de estado.
const (
	faseEnviando  = "enviando" // gravada antes de enviar: daqui em diante a ordem nunca é reenviada
	faseEntregue  = "entregue" // está na conversa; falta a resposta
	faseConcluida = "concluida"
)

// Registro é o que a ponte guarda de cada ordem. O texto e o código da ordem nunca são gravados.
type Registro struct {
	Fase          string    `json:"fase"`
	Em            time.Time `json:"em"`
	Desde         int       `json:"desde"`         // última posição da conversa antes do envio
	Run           string    `json:"run,omitempty"` // execução do T3 que recebeu a ordem
	Situacao      Situacao  `json:"situacao"`      // situação a publicar (fase concluida)
	Publicada     bool      `json:"publicada"`
	AvisoEntregue bool      `json:"aviso_entregue,omitempty"`
	Recusas       int       `json:"recusas,omitempty"` // publicações recusadas pela fila
}

// Estado é o arquivo local que impede entregar duas vezes e usar um código duas vezes.
type Estado struct {
	UltimoPasso int64                `json:"ultimo_passo"`
	Erros       int                  `json:"erros"`
	Bloqueada   bool                 `json:"bloqueada"`
	Ordens      map[string]*Registro `json:"ordens"`
}

// Cofre é a pasta local da ponte (0700, arquivos 0600).
type Cofre struct{ Pasta string }

// conferirPasta recusa pasta que outra conta do computador acessa, ou atalho no lugar dela.
func (c Cofre) conferirPasta() error {
	info, err := os.Lstat(c.Pasta)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("a pasta da ponte precisa ser uma pasta comum com permissão 0700")
	}
	return nil
}

// gravar troca o arquivo de uma vez e força a escrita no disco: o registro do envio precisa sobreviver a uma queda de energia.
func (c Cofre) gravar(nome string, dados []byte) error {
	if err := os.MkdirAll(c.Pasta, 0o700); err != nil {
		return err
	}
	if err := c.conferirPasta(); err != nil {
		return err
	}
	return storage.GravarAtomico(filepath.Join(c.Pasta, nome), bytes.NewReader(dados), true)
}

// ler devolve o conteúdo de um arquivo protegido da pasta. Atalho (link simbólico) é recusado.
func (c Cofre) ler(nome string) (string, error) {
	if err := c.conferirPasta(); err != nil {
		return "", err
	}
	caminho := filepath.Join(c.Pasta, nome)
	info, err := os.Lstat(caminho)
	if err != nil {
		return "", fmt.Errorf("arquivo %s: %w", nome, errors.Unwrap(err))
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("arquivo %s: precisa ser um arquivo comum", nome)
	}
	b, err := config.LerArquivoProtegido(caminho, 1)
	if err != nil {
		return "", fmt.Errorf("arquivo %s: %w", nome, err)
	}
	return string(b), nil
}

func (c Cofre) Segredo() (string, error) { return c.ler(arquivoTOTP) }

// Cadastrar sorteia o segredo do autenticador. Um cadastro novo zera o bloqueio, mas mantém as ordens já vistas.
func (c Cofre) Cadastrar(substituir bool) (string, error) {
	if err := os.MkdirAll(c.Pasta, 0o700); err != nil {
		return "", err
	}
	if err := c.conferirPasta(); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(c.Pasta, arquivoTOTP)); err == nil && !substituir {
		return "", errors.New("já existe um código cadastrado; use --substituir para trocar")
	}
	e, err := c.Carregar()
	if errors.Is(err, fs.ErrNotExist) {
		e, err = &Estado{Ordens: map[string]*Registro{}}, nil
	}
	if err != nil {
		return "", err
	}
	segredo, err := totp.NovoSegredo()
	if err != nil {
		return "", err
	}
	e.Erros, e.Bloqueada = 0, false
	e.UltimoPasso = 0 // os passos usados eram do segredo antigo
	if err := c.Salvar(e); err != nil {
		return "", err
	}
	return segredo, c.gravar(arquivoTOTP, []byte(segredo))
}

// Carregar lê o estado. Arquivo ausente, ilegível ou incompleto é erro: sem saber o que já foi entregue, a ponte não entrega nada.
func (c Cofre) Carregar() (*Estado, error) {
	if err := c.conferirPasta(); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(c.Pasta, arquivoEstado))
	if err != nil {
		return nil, err
	}
	var e Estado
	danificado := errors.New("o arquivo de estado está danificado")
	if err := json.Unmarshal(b, &e); err != nil || e.Ordens == nil {
		return nil, danificado
	}
	for _, r := range e.Ordens {
		if r == nil {
			return nil, danificado
		}
	}
	return &e, nil
}

func (c Cofre) Salvar(e *Estado) error {
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return c.gravar(arquivoEstado, b)
}

var reID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func idValido(id string) bool { return reID.MatchString(id) }

// Recusa é o motivo de não entregar uma ordem.
type Recusa struct {
	Situacao  Situacao
	ContaErr  bool // código errado ou já utilizado
	SemGravar bool // publicada sem entrar no estado, para a fila não conseguir fazer o arquivo crescer
}

// PassoDoCodigo devolve o passo do código quando ele confere com o horário de criação da ordem e ainda não foi usado; senão, zero.
// Todo código válido visto é consumido, mesmo que a ordem seja recusada: a fila não pode reaproveitá-lo em outro texto. A exceção
// é o código de uma data adiante do relógio: consumi-lo deixaria a fila, à força de tentativas, travar os códigos verdadeiros.
func PassoDoCodigo(segredo string, o Ordem, e *Estado, agora time.Time) int64 {
	if o.CriadaEm.IsZero() {
		return 0
	}
	passo, ok := totp.Conferir(segredo, o.Codigo, o.CriadaEm)
	if !ok || passo <= e.UltimoPasso || passo > totp.PassoDe(agora)+folgaPassos {
		return 0
	}
	return passo
}

// Conferir decide se a ordem pode ser entregue. Devolve o passo a consumir (também nas recusas) e não altera o estado.
func Conferir(segredo string, o Ordem, e *Estado, agora time.Time) (int64, *Recusa) {
	passo := PassoDoCodigo(segredo, o, e, agora)
	if e.Bloqueada {
		return passo, &Recusa{Situacao: Situacao{Estado: SituacaoRecusada, Texto: "Ponte bloqueada por código errado. Desbloqueie no computador."}, SemGravar: true}
	}
	if o.CriadaEm.IsZero() {
		return 0, &Recusa{Situacao: Situacao{Estado: SituacaoRecusada, Texto: "Data de criação da ordem ausente."}, SemGravar: true}
	}
	if agora.Sub(o.CriadaEm) > validade {
		return passo, &Recusa{Situacao: Situacao{Estado: SituacaoExpirada, Texto: "Ordem com mais de 12 horas."}, SemGravar: true}
	}
	rec := func(texto string) (int64, *Recusa) {
		return passo, &Recusa{Situacao: Situacao{Estado: SituacaoRecusada, Texto: texto}, ContaErr: passo == 0}
	}
	if a := strings.TrimSpace(string(o.Anexos)); a != "" && a != "null" && a != "[]" {
		return rec("A ponte não aceita anexos.")
	}
	// quebra de linha e tabulação são permitidas no texto; o restante segue a regra de caracteres de controle do sistema
	if !utf8.ValidString(o.Texto) || strings.TrimSpace(o.Texto) == "" || utf8.RuneCountInString(o.Texto) > tetoTexto ||
		apperr.TemControle(strings.NewReplacer("\n", " ", "\t", " ").Replace(o.Texto)) {
		return rec("Texto vazio, maior que 2.000 caracteres ou com caracteres de controle.")
	}
	if o.CriadaEm.After(agora.Add(folgaRelogio)) {
		return rec("Data de criação no futuro.")
	}
	if passo == 0 {
		return rec("Código do autenticador incorreto ou já utilizado. Gere um novo.")
	}
	return passo, nil
}
