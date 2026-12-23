// Package contrato é a suíte de contrato dos conectores genéricos da Central de integrações (integracoes.Conector): todo conector novo
// (Melhor Envio, Serasa, Stone…) a roda contra o seu servidor falso, em Go, sem rede. É a irmã de canais/conector/contrato, que vale
// para os canais de venda. O que a suíte garante é o que a Central assume de qualquer conector: cartão no catálogo, formulário de
// chaves bem formado, recusa de credencial vazia ou errada sem vazar segredo e, no OAuth, URL de autorização com state e retorno.
package contrato

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/integracoes"
)

// Caso descreve o conector sob teste e as credenciais que o servidor falso dele aceita ou recusa.
type Caso struct {
	Conector integracoes.Conector
	// Valida é uma credencial que o falso aceita (para OAuth, obtenha-a pela troca do código antes de chamar Verificar).
	Valida integracoes.Credenciais
	// Ruim é uma credencial no formato certo que o falso recusa.
	Ruim integracoes.Credenciais
	// Segredos são valores que nunca podem aparecer numa mensagem de erro (client secret, token).
	Segredos []string
}

var nomeCampo = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
var rotaRetorno = regexp.MustCompile(`^[a-z0-9]{3,40}$`)

// Verificar roda a suíte.
func Verificar(t *testing.T, c Caso) {
	t.Helper()
	ctx := context.Background()
	con := c.Conector

	t.Run("cartão no catálogo", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("o conector %q não tem cartão genérico no catálogo da Central: %v", con.ID(), r)
			}
		}()
		integracoes.New(nil, nil).Registrar(con)
	})

	t.Run("campos do formulário", func(t *testing.T) {
		vistos := map[string]bool{}
		for _, f := range con.Campos() {
			if !nomeCampo.MatchString(f.Nome) || vistos[f.Nome] || strings.TrimSpace(f.Rotulo) == "" {
				t.Errorf("campo inválido ou repetido: %+v", f)
			}
			vistos[f.Nome] = true
		}
	})

	oc, oauth := con.(integracoes.ConectorOAuth)
	t.Run("iniciar", func(t *testing.T) {
		u, err := con.Iniciar(ctx, integracoes.IniciarEntrada{Ambiente: "sandbox"})
		switch {
		case oauth && len(con.Campos()) == 0:
			// só OAuth: o início fica por conta da Central (ConectorOAuth); Iniciar devolve ErrSemOAuth
			if err != integracoes.ErrSemOAuth {
				t.Errorf("conector só OAuth: Iniciar deveria devolver ErrSemOAuth, veio %v %q", err, u)
			}
		case err == integracoes.ErrSemOAuth && len(con.Campos()) == 0:
			t.Error("sem OAuth e sem campos: o conector não tem como conectar")
		}
	})

	t.Run("testar recusa credencial vazia ou errada", func(t *testing.T) {
		for nome, cred := range map[string]integracoes.Credenciais{"vazia": {}, "ruim": c.Ruim} {
			if cred == nil {
				continue
			}
			_, err := con.Testar(ctx, cred, "sandbox")
			if err == nil {
				t.Errorf("credencial %s deveria ser recusada", nome)
				continue
			}
			vazaSegredo(t, err.Error(), c.Segredos)
		}
	})

	if c.Valida != nil {
		t.Run("testar aceita credencial válida", func(t *testing.T) {
			r, err := con.Testar(ctx, c.Valida, "sandbox")
			if err != nil {
				t.Fatal(err)
			}
			if r.Apelido == "" {
				t.Error("o teste deveria sugerir um apelido para a conexão")
			}
		})
	}

	if oauth {
		t.Run("oauth", func(t *testing.T) {
			if !rotaRetorno.MatchString(oc.RotaRetorno()) {
				t.Errorf("rota de retorno inválida: %q", oc.RotaRetorno())
			}
			if !oc.OAuthDisponivel() {
				t.Skip("aplicativo não configurado: URL de autorização não se aplica")
			}
			for _, amb := range []string{"producao", "sandbox"} {
				u, err := url.Parse(oc.URLAutorizacao("estado-x", "https://api.nitrous.test/v1/integracoes/retorno/"+oc.RotaRetorno(), amb))
				if err != nil || u.Query().Get("state") != "estado-x" || !strings.HasSuffix(u.Query().Get("redirect_uri"), "/retorno/"+oc.RotaRetorno()) {
					t.Errorf("URL de autorização (%s) sem state ou redirect_uri: %v %v", amb, u, err)
				}
			}
			_, _, err := oc.TrocarCodigo(ctx, "codigo-inventado", "https://api.nitrous.test/x", "sandbox")
			if err == nil {
				t.Error("código inventado deveria ser recusado")
			} else {
				vazaSegredo(t, err.Error(), c.Segredos)
			}
			if _, _, err := oc.Renovar(ctx, integracoes.Credenciais{"access_token": "x", "refresh_token": "inventado"}, "sandbox"); err != integracoes.ErrReautorizar {
				t.Errorf("renovação recusada deveria virar ErrReautorizar, veio %v", err)
			}
		})
	}
}

func vazaSegredo(t *testing.T, msg string, segredos []string) {
	t.Helper()
	for _, s := range segredos {
		if s != "" && strings.Contains(msg, s) {
			t.Errorf("a mensagem de erro vazou um segredo: %q", msg)
		}
	}
}
