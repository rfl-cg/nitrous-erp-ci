package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ResultadoCopia resume uma cópia disco para bucket.
type ResultadoCopia struct {
	Copiados, Iguais, Ignorados, Falhas int
	Bytes                               int64
}

// OpcoesCopia ajusta CopiarDisco.
type OpcoesCopia struct {
	SoSimular bool // não grava nada; só conta o que copiaria
	Verificar bool // depois de copiar, baixa o objeto e confere o SHA-256 (além do tamanho e do metadado)
	Log       func(format string, args ...any)
}

// CopiarDisco copia os arquivos de dir para o bucket, com a mesma chave que o Disk usa (caminho relativo). É idempotente:
// o que já está no bucket com o mesmo tamanho e SHA-256 é pulado; nunca apaga a origem nem objeto de outra chave (só descarta o objeto que ele mesmo acabou de gravar, se o arquivo mudou durante a cópia). Cada cópia é conferida
// pelo tamanho e pelo SHA-256 gravado; com Verificar, relendo o objeto.
func CopiarDisco(ctx context.Context, dir string, dst *S3, op OpcoesCopia) (ResultadoCopia, error) {
	var res ResultadoCopia
	logf := op.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		key := filepath.ToSlash(rel)
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".envio-") || ValidarChave(key) != nil {
			res.Ignorados++
			logf("ignorado: %s", key)
			return nil
		}
		if err := copiarUm(ctx, p, key, dst, op, &res); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			res.Falhas++
			logf("FALHA: %s: %v", key, err)
		}
		return nil
	})
	return res, err
}

func copiarUm(ctx context.Context, caminho, key string, dst *S3, op OpcoesCopia, res *ResultadoCopia) error {
	f, err := os.Open(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	sha, tam, err := SHA256Reader(f)
	if err != nil {
		return err
	}
	m, err := dst.Head(ctx, key)
	if err == nil && m.Tamanho == tam && m.SHA256 == sha {
		res.Iguais++
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if op.SoSimular {
		res.Copiados++
		res.Bytes += tam
		return nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// Reconfere o arquivo enquanto sobe: se ele mudou entre o primeiro cálculo e o envio, o objeto é descartado.
	h := sha256.New()
	if err := dst.PutStreamSHA(ctx, key, io.TeeReader(f, h), sha); err != nil {
		return err
	}
	//token:ok o resumo sai do fluxo que acabou de subir (TeeReader); token só tem a forma em memória e a de leitor inteiro
	if got := hex.EncodeToString(h.Sum(nil)); got != sha {
		_ = dst.Delete(ctx, key)
		return errors.New("o arquivo foi alterado durante a cópia; execute novamente")
	}
	m, err = dst.Head(ctx, key)
	if err != nil {
		return err
	}
	if m.Tamanho != tam || m.SHA256 != sha {
		return fmt.Errorf("o objeto salvo não confere (tamanho %d, esperado %d)", m.Tamanho, tam)
	}
	if op.Verificar {
		rc, err := dst.Open(ctx, key)
		if err != nil {
			return err
		}
		got, n, err := SHA256Reader(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if got != sha || n != tam {
			return errors.New("o conteúdo baixado não confere com o arquivo de origem")
		}
	}
	res.Copiados++
	res.Bytes += tam
	return nil
}
