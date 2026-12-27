package httpapi

import (
	"io"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
)

// LerUpload é a leitura única do arquivo enviado por multipart (DUP-94): fecha o arquivo e lê no máximo max+1 bytes.
// O byte a mais é de propósito: quem confere o tamanho é o service (regra 1, o MCP chama o mesmo service e não passa por
// aqui), e ele só vê que o arquivo passou do teto se receber mais que max. Ler só max cortava o arquivo em silêncio e o
// leitor reclamava do conteúdo («XML inválido»), não do tamanho.
func LerUpload(f huma.FormFile, max int64) ([]byte, error) {
	if !f.IsSet || f.File == nil {
		return nil, apperr.InvalidMsg("Selecione o arquivo.")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		// falha do disco ou do multipart, não do arquivo: o usuário vê o 422 de sempre e a causa vai ao log e ao Sentry (ROB-40)
		return nil, apperr.InvalidCausa("Não foi possível ler o arquivo.", err)
	}
	return b, nil
}
