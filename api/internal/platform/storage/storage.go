// Package storage guarda arquivos (fotos e anexos). Em dev usa o disco; em produção, um bucket S3/R2
// com a mesma interface.
package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"nitrous/api/internal/platform/observ"
)

type Storage interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Remover apaga a chave do armazenamento depois que a ação do usuário já foi feita (a transação confirmou, ou a gravação que ia usar o
// arquivo falhou). Arquivo que já não existe é ok. Qualquer outro erro nunca volta ao usuário (o que ele pediu já aconteceu), mas deixa
// rastro: vai ao Sentry (observ.Falha, com a operação) e ao log, com a chave e sem o conteúdo, para o arquivo órfão não sumir de vista (ROB-66).
// Chame sempre DEPOIS do commit: apagar dentro da transação perde o arquivo se ela desfizer.
func Remover(ctx context.Context, st Storage, chave, operacao string) {
	if st == nil || chave == "" {
		return
	}
	err := st.Delete(ctx, chave)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return
	}
	slog.WarnContext(ctx, "armazenamento: não excluiu o arquivo", "acao", operacao, "chave", chave, "erro", err)
	observ.Falha(ctx, operacao, err)
}

// ErrChaveInvalida é o erro de uma chave que sairia de Dir (com «..», absoluta ou vazia). A chave nunca é reescrita em silêncio (SEG-32).
var ErrChaveInvalida = errors.New("chave de armazenamento inválida")

// Permissões do disco (SEG-32, menor privilégio): só o dono (o processo da API, uid 65532) lê e grava. O backup roda como root e
// restaura devolvendo o dono a 65532 (deploy/backup/uploads-backup.sh), então ninguém mais precisa ler. Vale só para o que é criado
// daqui em diante: arquivo e pasta que já existem (gravados com 0644/0755) continuam lidos e gravados como estão, sem chmod.
const (
	permArquivo os.FileMode = 0o600
	permPasta   os.FileMode = 0o700
)

type Disk struct{ Dir string }

// path junta Dir com a chave. A contenção é uma regra, não um texto apagado: `filepath.IsLocal` recusa «..» que saia, caminho absoluto
// e chave vazia; a chave que se reduz à própria Dir («.», «a/..») também é recusada (gravaria um arquivo no lugar da pasta). A chave
// inválida volta como ErrChaveInvalida em vez de virar outra chave.
func (d Disk) path(key string) (string, error) {
	if err := ValidarChave(key); err != nil { // a mesma regra do bucket (STO-01): o que um recusa, o outro também recusa
		return "", err
	}
	local := filepath.FromSlash(key)
	if !filepath.IsLocal(local) || filepath.Clean(local) == "." {
		return "", ErrChaveInvalida
	}
	return filepath.Join(d.Dir, local), nil
}

// preparar devolve o caminho da chave com a pasta pai criada (0700 só para o que ainda não existe).
func (d Disk) preparar(key string) (string, error) {
	p, err := d.path(key)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), permPasta); err != nil {
		return "", err
	}
	return p, nil
}

func (d Disk) Put(_ context.Context, key string, data []byte) error {
	p, err := d.preparar(key)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, permArquivo)
}

func (d Disk) Get(_ context.Context, key string) ([]byte, error) {
	p, err := d.path(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (d Disk) Delete(_ context.Context, key string) error {
	p, err := d.path(key)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// Streamer é o que um armazenamento oferece para arquivos grandes (o pacote do contador): grava de um leitor e abre para leitura,
// sem carregar o arquivo inteiro na memória. Quem não implementa cai em Put e Get.
type Streamer interface {
	PutStream(ctx context.Context, key string, r io.Reader) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
}

func (d Disk) PutStream(_ context.Context, key string, r io.Reader) error {
	p, err := d.preparar(key)
	if err != nil {
		return err
	}
	return GravarAtomico(p, r, false)
}

// GravarAtomico grava o conteúdo num arquivo temporário (0600) da mesma pasta e troca o destino de uma vez: quem lê vê o arquivo
// antigo ou o novo, nunca um pedaço. Com «sincronizar», força a escrita do arquivo e da pasta no disco antes de devolver, para o
// que precisa sobreviver a uma queda de energia.
func GravarAtomico(destino string, r io.Reader, sincronizar bool) error {
	// o CreateTemp já cria o arquivo com 0600; nada alarga isso.
	tmp, err := os.CreateTemp(filepath.Dir(destino), ".envio-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, r)
	if err == nil && sincronizar {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), destino)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if !sincronizar {
		return nil
	}
	pasta, err := os.Open(filepath.Dir(destino))
	if err != nil {
		return err
	}
	defer pasta.Close()
	return pasta.Sync()
}

func (d Disk) Open(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := d.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}
