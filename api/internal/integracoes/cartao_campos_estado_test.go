package integracoes

// TEST-125: o cartão da Central, a conferência das chaves digitadas e o «state» do retorno do OAuth. Sem banco e sem rede.

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

type conectorFalso struct {
	id     string
	campos []Campo
}

func (c conectorFalso) ID() string      { return c.id }
func (c conectorFalso) Campos() []Campo { return c.campos }
func (c conectorFalso) Iniciar(context.Context, IniciarEntrada) (string, error) {
	return "", ErrSemOAuth
}
func (c conectorFalso) Testar(context.Context, Credenciais, string) (Teste, error) {
	return Teste{}, nil
}

type conectorOAuthFalso struct {
	conectorFalso
	disponivel bool
}

func (c conectorOAuthFalso) OAuthDisponivel() bool                { return c.disponivel }
func (c conectorOAuthFalso) RotaRetorno() string                  { return c.id }
func (c conectorOAuthFalso) URLAutorizacao(_, _, _ string) string { return "" }
func (c conectorOAuthFalso) TrocarCodigo(context.Context, string, string, string) (Credenciais, time.Time, error) {
	return nil, time.Time{}, nil
}
func (c conectorOAuthFalso) Renovar(context.Context, Credenciais, string) (Credenciais, time.Time, error) {
	return nil, time.Time{}, nil
}

func cartaoDe(t *testing.T, id string) metadado {
	t.Helper()
	m, ok := metadadoDe(id)
	if !ok {
		t.Fatalf("cartão %q fora do catálogo", id)
	}
	return m
}

func TestEstadoDoCartaoSemConexao(t *testing.T) {
	chaves := []Campo{{Nome: "token", Rotulo: "Token"}}
	for _, c := range []struct {
		nome       string
		id         string
		conector   Conector
		pronto     bool
		aguardando bool
		estado     string
		rotulo     string
	}{
		{"genérico sem conector", "correios", nil, false, false, EstDisponivel, "Disponível"},
		{"genérico com conector", "correios", conectorFalso{id: "correios", campos: chaves}, true, false, EstDisponivel, "Disponível"},
		{"OAuth sem aplicativo registrado", "mp", conectorOAuthFalso{conectorFalso{id: "mp"}, false}, true, true, EstDisponivel, "Disponível"},
		{"OAuth sem aplicativo, mas com chaves", "mp", conectorOAuthFalso{conectorFalso{id: "mp", campos: chaves}, false}, true, false, EstDisponivel, "Disponível"},
		{"OAuth registrado", "mp", conectorOAuthFalso{conectorFalso{id: "mp"}, true}, true, false, EstDisponivel, "Disponível"},
		{"canal é do módulo de origem", "ml", nil, true, false, EstDisponivel, "Disponível"},
		{"banco é do módulo de origem", "inter", nil, true, false, EstDisponivel, "Disponível"},
		{"importação de arquivo", "cielo", nil, true, false, EstDisponivel, "Disponível"},
		{"exige contrato", "serasa", nil, false, false, EstContrato, "Requer contrato"},
		{"documento nativo do Fiscal (MDF-e)", "mdfe", nil, false, false, EstDisponivel, "Disponível"},
		{"canal de venda é do módulo de origem", "nuvem", nil, true, false, EstDisponivel, "Disponível"},
		{"banco novo é do módulo de origem", "itau", nil, true, false, EstDisponivel, "Disponível"},
	} {
		s := New(nil, nil)
		if c.conector != nil {
			s.Registrar(c.conector)
		}
		m := cartaoDe(t, c.id)
		got := s.estadoCartao(m, nil, true)
		if got.ConectorPronto != c.pronto || got.AguardandoCredenciais != c.aguardando || got.Estado != c.estado || got.EstadoRotulo != c.rotulo {
			t.Errorf("%s: %+v", c.nome, got)
		}
		if got.ID != m.ID || got.Nome != m.Nome || got.Fonte != m.Fonte || got.Conexoes != 0 || got.Aviso != "" || got.UltimaSync != nil || got.Selos == nil {
			t.Errorf("%s: dados do catálogo: %+v", c.nome, got)
		}
	}
}

func TestEstadoDoCartaoComConexoes(t *testing.T) {
	t1 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	const generico = "Reconecte para retomar a sincronização"
	ok := resumo{Apelido: "Loja A", Estado: "conectada", UltimaSync: &t1}
	atencao := resumo{Apelido: "Loja B", Estado: "conectada", UltimaSync: &t2, Atencao: "Certificado vence em 3 dias"}
	reconectar := resumo{Apelido: "Loja C", Estado: "reconectar"}
	comMensagem := resumo{Apelido: "Loja D", Estado: "erro", Erro: "O banco recusou o último teste."}
	semMensagem := resumo{Apelido: "Loja E", Estado: "erro"}
	for _, c := range []struct {
		nome     string
		rs       []resumo
		detalhar bool
		estado   string
		aviso    string
		ultima   *time.Time
	}{
		{"uma conectada", []resumo{ok}, true, EstConectada, "", &t1},
		{"a sincronização mais recente", []resumo{atencao, ok}, true, EstConectada, "Certificado vence em 3 dias", &t2},
		{"reconectar com detalhe", []resumo{ok, reconectar}, true, EstErro, "Loja C precisa reconectar", &t1},
		{"erro com mensagem", []resumo{comMensagem}, true, EstErro, "O banco recusou o último teste.", nil},
		{"erro sem mensagem", []resumo{semMensagem}, true, EstErro, generico, nil},
		{"o erro toma o lugar da atenção", []resumo{atencao, comMensagem}, true, EstErro, "O banco recusou o último teste.", &t2},
		{"a atenção não toma o lugar do erro", []resumo{comMensagem, atencao}, true, EstErro, "O banco recusou o último teste.", &t2},
		{"vale o primeiro erro", []resumo{comMensagem, reconectar}, true, EstErro, "O banco recusou o último teste.", nil},
		{"sem permissão da origem não sai o apelido", []resumo{reconectar}, false, EstErro, generico, nil},
		{"sem permissão da origem não sai a mensagem", []resumo{comMensagem}, false, EstErro, generico, nil},
	} {
		got := New(nil, nil).estadoCartao(cartaoDe(t, "inter"), c.rs, c.detalhar)
		if got.Estado != c.estado || got.Aviso != c.aviso || got.Conexoes != len(c.rs) || got.EstadoRotulo != rotuloEstado[c.estado] {
			t.Errorf("%s: estado %q aviso %q conexões %d", c.nome, got.Estado, got.Aviso, got.Conexoes)
		}
		if !reflect.DeepEqual(got.UltimaSync, c.ultima) {
			t.Errorf("%s: última sincronização %v, quer %v", c.nome, got.UltimaSync, c.ultima)
		}
	}
}

func TestValidarCamposDasChaves(t *testing.T) {
	c := conectorFalso{id: "correios", campos: []Campo{
		{Nome: "usuario", Rotulo: "Usuário", Obrigatorio: true},
		{Nome: "contrato", Rotulo: "Contrato"},
	}}
	s := &Service{}
	cred, err := s.validarCampos(c, map[string]string{"usuario": "  maria  ", "contrato": "   "})
	if err != nil || !reflect.DeepEqual(cred, Credenciais{"usuario": "maria"}) {
		t.Fatalf("apara e descarta o opcional vazio: %v %v", map[string]string(cred), err)
	}
	if _, err := s.validarCampos(c, map[string]string{"usuario": strings.Repeat("a", 4000)}); err != nil {
		t.Fatalf("4000 é o teto e cabe: %v", err)
	}
	for _, x := range []struct {
		nome string
		in   map[string]string
		quer map[string]string
	}{
		{"nada veio", nil, map[string]string{"campos.usuario": "Informe usuário."}},
		{"obrigatório só de espaços", map[string]string{"usuario": " "}, map[string]string{"campos.usuario": "Informe usuário."}},
		{"grande demais", map[string]string{"usuario": "a", "contrato": strings.Repeat("a", 4001)}, map[string]string{"campos.contrato": "Valor grande demais."}},
		{"campo que o conector não declara", map[string]string{"usuario": "a", "senha": "x"}, map[string]string{"campos.senha": "Campo desconhecido."}},
	} {
		_, err := s.validarCampos(c, x.in)
		e, ok := apperr.As(err)
		if !ok || !reflect.DeepEqual(e.Fields, x.quer) {
			t.Errorf("%s: %v, quer %v", x.nome, err, x.quer)
		}
	}
}

func TestAbrirEstadoDoOAuth(t *testing.T) {
	k := chave32(t)
	cofre := servicoComAnel(t, 1, map[byte][]byte{1: k}, false).cofre
	agora := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	bom := estadoOAuth{Tenant: uuid.New(), ID: uuid.New(), Expira: agora.Add(10 * time.Minute).Unix()}
	selar := func(e estadoOAuth) string {
		s, err := cofre.selarEstado(e)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	cifrar := func(texto, contexto string) string {
		b, err := cofre.c.Cifrar([]byte(texto), contexto)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	selado := selar(bom)
	if got, err := cofre.abrirEstado(selado, agora); err != nil || got != bom {
		t.Fatalf("ida e volta: %+v %v", got, err)
	}
	if got, err := cofre.abrirEstado(selado, time.Unix(bom.Expira, 0)); err != nil || got != bom {
		t.Fatalf("no último segundo ainda vale: %v", err)
	}
	outro := servicoComAnel(t, 1, map[byte][]byte{1: chave32(t)}, false).cofre
	bruto, err := base64.RawURLEncoding.DecodeString(selado)
	if err != nil {
		t.Fatal(err)
	}
	bruto[len(bruto)-1] ^= 1
	for _, c := range []struct {
		nome  string
		cofre *Cofre
		s     string
		agora time.Time
	}{
		{"vencido", cofre, selado, time.Unix(bom.Expira+1, 0)},
		{"sem chave mestra", nil, selado, agora},
		{"cofre vazio", &Cofre{}, selado, agora},
		{"vazio", cofre, "", agora},
		{"não é base64", cofre, "%%%", agora},
		{"longo demais", cofre, strings.Repeat("A", 601), agora},
		{"adulterado", cofre, base64.RawURLEncoding.EncodeToString(bruto), agora},
		{"de outra chave", outro, selado, agora},
		{"cifrado para outro uso", cofre, cifrar(`{}`, "integracoes|outra-coisa"), agora},
		{"não é JSON", cofre, cifrar("x", "integracoes|estado"), agora},
		{"sem empresa", cofre, selar(estadoOAuth{ID: bom.ID, Expira: bom.Expira}), agora},
		{"sem conexão", cofre, selar(estadoOAuth{Tenant: bom.Tenant, Expira: bom.Expira}), agora},
	} {
		if got, err := c.cofre.abrirEstado(c.s, c.agora); err != errEstadoOAuth || got != (estadoOAuth{}) {
			t.Errorf("%s: %+v %v", c.nome, got, err)
		}
	}
}

// INT-02: os canais e os bancos que já conectam saem como «disponível» e a Central lê a conta da fonte certa, sem cartão preso em «Em breve».
func TestCartoesDeCanalEBancoSaemDisponiveis(t *testing.T) {
	canais := map[string]string{"ml": "ml", "magalu": "magalu", "amz": "amazon", "nuvem": "nuvemshop", "shopify": "shopify", "tray": "tray", "shopee": "shopee"}
	bancos := map[string]string{"inter": "077", "bb": "001", "sicoob": "756", "bradesco": "237", "sicredi": "748", "c6": "336", "itau": "341"}
	vistos := map[string]string{}
	for _, m := range catalogo {
		var chave string
		switch m.Fonte {
		case FonteCanais:
			if canais[m.ID] != m.ProvedorCanal {
				t.Errorf("%s: canal %q, quer %q", m.ID, m.ProvedorCanal, canais[m.ID])
			}
			chave = "canal " + m.ProvedorCanal
		case FonteBancos:
			if bancos[m.ID] != m.BancoCodigo {
				t.Errorf("%s: banco %q, quer %q", m.ID, m.BancoCodigo, bancos[m.ID])
			}
			chave = "banco " + m.BancoCodigo
		default:
			continue
		}
		if m.Situacao != EstDisponivel || m.RotaConfig == "" || m.PermOrigem == "" || len(m.Faz) == 0 || len(m.Precisa) == 0 {
			t.Errorf("%s: cartão incompleto ou em breve: %+v", m.ID, m)
		}
		if outro, ok := vistos[chave]; ok {
			t.Errorf("%s e %s leem a mesma fonte (%s)", m.ID, outro, chave)
		}
		vistos[chave] = m.ID
	}
	if len(vistos) != len(canais)+len(bancos) {
		t.Errorf("fontes lidas: %d, quer %d", len(vistos), len(canais)+len(bancos))
	}
	// estado vindo da conta: conectada → «Conectada»; pedindo reconexão → «Com erro» com o nome da conta
	for id := range map[string]bool{"nuvem": true, "shopify": true, "tray": true, "shopee": true, "c6": true, "itau": true} {
		m := cartaoDe(t, id)
		if got := New(nil, nil).estadoCartao(m, []resumo{{Apelido: "Loja A", Estado: "conectada"}}, true); got.Estado != EstConectada || got.Conexoes != 1 {
			t.Errorf("%s com conta conectada: %+v", id, got)
		}
		if got := New(nil, nil).estadoCartao(m, []resumo{{Apelido: "Loja A", Estado: "reconectar"}}, true); got.Estado != EstErro || got.Aviso != "Loja A precisa reconectar" {
			t.Errorf("%s com conta a reconectar: %+v", id, got)
		}
	}
}
