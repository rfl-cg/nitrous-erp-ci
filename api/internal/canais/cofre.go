package canais

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/segredo"
)

// Cofre cifra as credenciais dos canais com uma subchave própria («nitrous-canais», HKDF da chave mestra): o segredo de um
// canal não abre o de outro uso (certificado, SMTP, 2FA) e pode girar à parte. O contexto autenticado (AAD) amarra o texto
// cifrado à empresa e à conta: copiar a linha para outra conta ou empresa não decifra.
//
// A credencial só existe em claro dentro de uma chamada ao canal: nunca em log, resposta de API, MCP, evento ou auditoria
// (conector.Credencial se imprime como «[credencial]»).
type Cofre struct{ c *segredo.Cofre }

// NovoCofre deriva a subchave dos canais da chave mestra.
func NovoCofre(mestre *segredo.Cofre) (*Cofre, error) {
	k, err := mestre.Derivar(rotuloCofre)
	if err != nil {
		return nil, err
	}
	return &Cofre{c: k}, nil
}

// Selada é a credencial cifrada, como vai para mkt_credenciais.
type Selada struct {
	Acesso, Renovacao []byte
	ExpiraEm          time.Time
	RenovacaoExpiraEm *time.Time
}

// rotuloCofre é o rótulo da subchave das credenciais dos canais (também usado pelo registro de colunas cifradas).
const rotuloCofre = "nitrous-canais"

func contexto(tenant, conta uuid.UUID, qual string) string {
	return "canais|" + tenant.String() + "|" + conta.String() + "|" + qual
}

func (v *Cofre) Selar(tenant, conta uuid.UUID, cr conector.Credencial) (Selada, error) {
	if v == nil || v.c == nil {
		return Selada{}, segredo.ErrNaoConfigurado
	}
	a, err := v.c.Cifrar([]byte(cr.Acesso), contexto(tenant, conta, "acesso"))
	if err != nil {
		return Selada{}, err
	}
	r, err := v.c.Cifrar([]byte(cr.Renovacao), contexto(tenant, conta, "renovacao"))
	if err != nil {
		return Selada{}, err
	}
	s := Selada{Acesso: a, Renovacao: r, ExpiraEm: cr.ExpiraEm}
	if !cr.RenovacaoExpiraEm.IsZero() {
		t := cr.RenovacaoExpiraEm
		s.RenovacaoExpiraEm = &t
	}
	return s, nil
}

func (v *Cofre) Abrir(tenant, conta uuid.UUID, s Selada) (conector.Credencial, error) {
	if v == nil || v.c == nil {
		return conector.Credencial{}, segredo.ErrNaoConfigurado
	}
	a, err := v.c.Decifrar(s.Acesso, contexto(tenant, conta, "acesso"))
	if err != nil {
		return conector.Credencial{}, err
	}
	r, err := v.c.Decifrar(s.Renovacao, contexto(tenant, conta, "renovacao"))
	if err != nil {
		return conector.Credencial{}, err
	}
	cr := conector.Credencial{Acesso: string(a), Renovacao: string(r), ExpiraEm: s.ExpiraEm}
	if s.RenovacaoExpiraEm != nil {
		cr.RenovacaoExpiraEm = *s.RenovacaoExpiraEm
	}
	return cr, nil
}

// estado é o envelope do «state» do OAuth: só a empresa, o registro de estado (uso único, no banco) e o vencimento, cifrados
// e autenticados. O callback é público: o envelope é o que prova que o retorno é de uma conexão que a gente iniciou.
type estado struct {
	Tenant uuid.UUID `json:"t"`
	ID     uuid.UUID `json:"i"`
	Expira int64     `json:"e"`
	// Extra é o que o canal pediu para lembrar entre o início e o retorno (Shopify: o endereço da loja que o vendedor informou).
	Extra string `json:"x,omitempty"`
}

var errEstado = errors.New("estado de autorização inválido ou vencido")

func (v *Cofre) SelarEstado(e estado) (string, error) {
	if v == nil || v.c == nil {
		return "", segredo.ErrNaoConfigurado
	}
	b, _ := json.Marshal(e)
	c, err := v.c.Cifrar(b, "canais|estado")
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(c), nil
}

func (v *Cofre) AbrirEstado(s string, agora time.Time) (estado, error) {
	if v == nil || v.c == nil {
		return estado{}, segredo.ErrNaoConfigurado
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(s) > 600 {
		return estado{}, errEstado
	}
	b, err := v.c.Decifrar(raw, "canais|estado")
	if err != nil {
		return estado{}, errEstado
	}
	var e estado
	if json.Unmarshal(b, &e) != nil || e.Tenant == uuid.Nil || e.ID == uuid.Nil || agora.Unix() > e.Expira {
		return estado{}, errEstado
	}
	return e, nil
}
