package gestaoclick

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/rede"
)

// BaixarFoto baixa uma imagem de produto pelo endereço que veio no registro (fora da API, sem as credenciais), até o limite em bytes.
// Só HTTPS e sem alcançar a rede interna (platform/rede); `locais` libera os dois para o servidor falso dos testes. Devolve o nome do
// arquivo e o conteúdo; a falha volta em frase para o relatório.
func BaixarFoto(ctx context.Context, endereco string, locais bool, limite int64) (string, []byte, error) {
	u, motivo := rede.ValidarURL(endereco, rede.Regras{ExigeHost: true, SoHTTPS: !locais})
	if motivo != rede.URLOk {
		return "", nil, apperr.InvalidMsg("Endereço de foto inválido (só HTTPS).")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endereco, nil)
	if err != nil {
		return "", nil, apperr.InvalidMsg("Endereço de foto inválido.")
	}
	res, err := rede.Politica{PermitirLocal: locais}.Cliente(60 * time.Second).Do(req)
	if err != nil {
		return "", nil, apperr.InvalidMsg("Não foi possível baixar a foto.")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", nil, apperr.InvalidMsg(fmt.Sprintf("Não foi possível baixar a foto (resposta %d).", res.StatusCode))
	}
	data, err := rede.LerCorpo(res.Body, limite)
	if errors.Is(err, rede.ErrCorpoGrande) {
		return "", nil, apperr.InvalidMsg("Foto maior que 5 MB.")
	}
	if err != nil {
		return "", nil, apperr.InvalidMsg("O download da foto foi interrompido. Execute novamente.")
	}
	return path.Base(u.Path), data, nil
}
