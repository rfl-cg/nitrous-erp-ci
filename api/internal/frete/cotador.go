package frete

import (
	"errors"
	"fmt"
)

// ErroAPI é uma recusa do provedor de frete (HTTP ou o corpo da resposta). Todos os conectores usam este tipo (cada pacote tem um
// alias `ErroAPI`), para o esqueleto de CotarComCache classificar o erro sem conhecer o provedor.
type ErroAPI struct {
	Status int
	Msg    string
}

func (e *ErroAPI) Error() string { return e.Msg }

// Credencial diz se o erro é de acesso (credencial inválida, sem permissão ou serviço não habilitado).
func (e *ErroAPI) Credencial() bool { return e.Status == 401 || e.Status == 403 }

// CotarComCache é o esqueleto comum dos Cotadores: consulta o cache pela chave, chama o provedor e guarda só o que deu certo.
// Erro de acesso vira ErrCredencial; erro para o qual dados devolve true (a regra de cada provedor: status de validação ou
// mensagem sobre o CEP) vira ErrDados; qualquer outro erro passa como veio (e nunca vai para o cache). cache nil = sem cache;
// dados nil = nenhum erro é de dados.
func CotarComCache(cache *Cache, chave string, cotar func() ([]Opcao, error), dados func(*ErroAPI) bool) ([]Opcao, error) {
	if ops, ok := cache.Pegar(chave); ok {
		return ops, nil
	}
	ops, err := cotar()
	if err == nil {
		cache.Guardar(chave, ops)
		return ops, nil
	}
	return nil, ClassificarErro(err, dados)
}

// ClassificarErro traduz o *ErroAPI de um provedor para ErrCredencial ou ErrDados; os demais erros voltam como estão.
func ClassificarErro(err error, dados func(*ErroAPI) bool) error {
	var e *ErroAPI
	switch {
	case !errors.As(err, &e):
	case e.Credencial():
		return fmt.Errorf("%w: %s", ErrCredencial, e.Msg)
	case dados != nil && dados(e):
		return fmt.Errorf("%w: %s", ErrDados, e.Msg)
	}
	return err
}
