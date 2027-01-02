package marketing

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

type linkEmail struct {
	Empresa, Cliente uuid.UUID
	EmailHash        [32]byte
	Revisao          int64
	Expira           int64
	Descadastro      bool
	Retorno          bool       `json:",omitempty"`
	Midia            string     `json:",omitempty"`
	Envio            *uuid.UUID `json:",omitempty"`
	// LINK-01: a mídia leva a promoção (para o cancelamento) e o instante do envio em microssegundos; zero = enviada antes da regra
	Campanha *uuid.UUID `json:",omitempty"`
	Emitido  int64      `json:",omitempty"`
}

type PaginaConsentimentoEmail struct {
	Empresa string `json:"empresa"`
	Email   string `json:"email"`
	Ativo   bool   `json:"ativo"`
	Retorno string `json:"retorno,omitempty"`
}

func assinaturaCom(chave, dados []byte) []byte {
	return segredo.HMAC(chave, []byte("nitrous:marketing:consentimento:v1:"), dados)
}

func (s *Service) assinatura(dados []byte) []byte { return assinaturaCom(s.assin.Chave(), dados) }

func hashEmailCom(chave []byte, empresa uuid.UUID, email string) [sha256.Size]byte {
	return [sha256.Size]byte(segredo.HMAC(chave, []byte("nitrous:marketing:email:v1:"), empresa[:], []byte(texto.NormalizarEmail(email))))
}

func (s *Service) hashEmail(empresa uuid.UUID, email string) [sha256.Size]byte {
	return hashEmailCom(s.assin.Chave(), empresa, email)
}

// conferirChave escolhe a conferência: com janela (consentimento) ou sempre aceitando a chave antiga (descadastro, LGPD).
func (s *Service) conferirChave(optOut bool) func(func([]byte) []byte, []byte) bool {
	if optOut {
		return s.assin.ConfereSempreLegado
	}
	return s.assin.Confere
}

// emailConfere compara o hash do e-mail que vai no link com o do e-mail atual do cliente (na janela, também com a chave antiga).
func (s *Service) emailConfere(hash [sha256.Size]byte, empresa uuid.UUID, email string, optOut bool) bool {
	return s.conferirChave(optOut)(func(k []byte) []byte { h := hashEmailCom(k, empresa, email); return h[:] }, hash[:])
}

func (s *Service) assinarLink(l linkEmail) string {
	dados, _ := json.Marshal(l)
	return base64.RawURLEncoding.EncodeToString(append(dados, s.assinatura(dados)...))
}

// abrirLink confere o link. optOut (link que só retira o consentimento) aceita sempre a chave antiga, com a janela ligada ou não.
func (s *Service) abrirLink(token string, descadastro, optOut bool) (l linkEmail, err error) {
	l, ok := s.lerAssinado(token, optOut)
	if !ok || l.Descadastro != descadastro || l.Expira < time.Now().Unix() {
		return l, apperr.NotFound("Link")
	}
	return l, nil
}

// lerAssinado confere só a assinatura: quem chama decide a validade.
func (s *Service) lerAssinado(token string, optOut bool) (l linkEmail, ok bool) {
	dados, err := base64.RawURLEncoding.DecodeString(token)
	if s.segredo == "" || err != nil || len(dados) <= sha256.Size {
		return l, false
	}
	corpo, mac := dados[:len(dados)-sha256.Size], dados[len(dados)-sha256.Size:]
	if !s.conferirChave(optOut)(func(k []byte) []byte { return assinaturaCom(k, corpo) }, mac) || json.Unmarshal(corpo, &l) != nil {
		return l, false
	}
	return l, true
}

func (s *Service) LinkDescadastro(empresa, cliente uuid.UUID, email string) string {
	return s.linkDescadastroEnvio(empresa, cliente, email, nil)
}

// URLDescadastro é o endereço da página de descadastro (a mesma dos e-mails de promoção) para um e-mail que outro módulo manda a um
// cliente que aceitou promoções, como o aviso de pontos a vencer da fidelidade.
func (s *Service) URLDescadastro(empresa, cliente uuid.UUID, email string) string {
	return strings.TrimRight(s.appURL, "/") + "/d/" + s.LinkDescadastro(empresa, cliente, email)
}

func (s *Service) linkDescadastroEnvio(empresa, cliente uuid.UUID, email string, envio *uuid.UUID) string {
	return s.assinarLink(linkEmail{Empresa: empresa, Cliente: cliente, Envio: envio, EmailHash: s.hashEmail(empresa, email),
		Expira: time.Now().AddDate(2, 0, 0).Unix(), Descadastro: true})
}

func (s *Service) PaginaPublica(ctx context.Context, token string, descadastro, confirmar, humano bool, detalhe, agente string) (out PaginaConsentimentoEmail, err error) {
	l, err := s.abrirLink(token, descadastro, descadastro)
	if err != nil {
		return out, err
	}
	// o caractere nulo não cabe numa coluna de texto do Postgres e viraria 500 numa página sem login
	detalhe = strings.ReplaceAll(detalhe, "\x00", "")
	if len(detalhe) > 500 || len(agente) > 500 {
		return out, apperr.Invalid(map[string]string{"detalhe": "Texto muito longo."})
	}
	// A assinatura identifica a empresa antes de abrir a transação normal com RLS.
	ctx = authctx.With(ctx, authctx.Principal{TenantID: l.Empresa, Canal: "link"})
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var c clienteEmail
		var err error
		if confirmar {
			c, err = travarClienteEmail(ctx, tx, l.Cliente)
		} else {
			c, err = confereCliente(ctx, tx, l.Cliente, false)
		}
		if err != nil {
			return err
		}
		// no descadastro, emailConfere já autentica o endereço: um e-mail antigo fora da regra atual também sai da lista
		if (!descadastro && !texto.EmailValido(c.email)) || !s.emailConfere(l.EmailHash, l.Empresa, c.email, descadastro) || (!descadastro && c.revisao != l.Revisao) {
			return apperr.NotFound("Link")
		}
		if l.Midia != "" {
			return apperr.NotFound("Link")
		}
		if confirmar {
			in := AlterarConsentimentoEmail{Ativo: !descadastro, Origem: "link", Detalhe: strings.TrimSpace(detalhe)}
			if descadastro {
				if err := revogarEndereco(ctx, tx, c.email, in, authctx.IP(ctx), agente); err != nil {
					return err
				}
				if l.Envio != nil {
					_, err = tx.Exec(ctx, `UPDATE mk_envios SET descadastrado_em=coalesce(descadastrado_em,now())
						WHERE id=$1 AND cliente_id=$2 AND email=$3`, *l.Envio, l.Cliente, c.email)
					if err != nil {
						return err
					}
				}
				bloqueado, err := tx.Exec(ctx, `INSERT INTO mk_bloqueios (email_normalizado, motivo, cliente_id, campanha_id)
					VALUES ($1,'descadastro',$2,(SELECT campanha_id FROM mk_envios WHERE id=$3 AND cliente_id=$2 AND email=$1))
					ON CONFLICT (tenant_id,email_normalizado) DO UPDATE SET motivo='descadastro',
						cliente_id=EXCLUDED.cliente_id, campanha_id=EXCLUDED.campanha_id, criado_em=now(), criado_por=NULL
					WHERE mk_bloqueios.motivo IN ('manual','devolvido')`, c.email, l.Cliente, l.Envio)
				if err != nil {
					return err
				}
				// vale também para quem já estava sem autorização: aí não há registro de consentimento
				if bloqueado.RowsAffected() > 0 {
					p := authctx.Atual(ctx)
					p.Tipo = "sistema"
					if err := audit.Log(authctx.With(ctx, p), tx, "mk_bloqueio", uuid.Must(uuid.NewV7()), "descadastrado", map[string]any{"origem": "link"}); err != nil {
						return err
					}
				}
				if humano {
					l.Envio = nil
					l.Descadastro = false
					l.Retorno = true
					l.Revisao = c.revisao
					if c.ativo {
						l.Revisao++
					}
					l.Expira = time.Now().Add(15 * time.Minute).Unix()
					out.Retorno = s.assinarLink(l)
				}
			} else {
				if l.Retorno {
					in.Detalhe = "Cliente confirmou que deseja voltar a receber promoções."
				}
				removido, err := tx.Exec(ctx, `DELETE FROM mk_bloqueios WHERE email_normalizado=$1 AND motivo='descadastro'`, c.email)
				if err != nil {
					return err
				}
				if err := gravarConsentimento(ctx, tx, l.Cliente, c, in, nil, authctx.IP(ctx), agente, removido.RowsAffected() > 0); err != nil {
					return err
				}
			}
			c.ativo = !descadastro
		}
		out.Ativo = c.ativo
		out.Email = texto.MascararEmail(c.email)
		return tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id=app_tenant()`).Scan(&out.Empresa)
	})
	return
}

// MotivoDescadastro registra uma resposta opcional, sem alterar a preferência.
func (s *Service) MotivoDescadastro(ctx context.Context, token, motivo string) error {
	switch motivo {
	case "frequencia", "desinteresse", "sem_pedido", "outro":
	default:
		return apperr.Invalid(map[string]string{"motivo": "Selecione um motivo de descadastro."})
	}
	l, err := s.abrirLink(token, false, true) // só registra o motivo de quem já saiu da lista
	if err != nil || !l.Retorno {
		return apperr.NotFound("Link")
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: l.Empresa, Canal: "link"})
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := travarClienteEmail(ctx, tx, l.Cliente)
		if err != nil {
			return err
		}
		if c.ativo || l.Revisao != c.revisao || !s.emailConfere(l.EmailHash, l.Empresa, c.email, true) {
			return apperr.NotFound("Link")
		}
		var bloqueio uuid.UUID
		err = tx.QueryRow(ctx, `UPDATE mk_bloqueios SET motivo_descadastro=coalesce(motivo_descadastro,$2)
			WHERE email_normalizado=$1 AND motivo IN ('descadastro','spam','pedido') RETURNING id`, c.email, motivo).Scan(&bloqueio)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Descadastro")
		}
		if err != nil {
			return err
		}
		p := authctx.Atual(ctx)
		p.Tipo = "sistema"
		return audit.Log(authctx.With(ctx, p), tx, "mk_bloqueio", bloqueio, "motivo_informado", map[string]any{"motivo": motivo})
	})
}
