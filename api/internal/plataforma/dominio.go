package plataforma

// CD-30: domínio, DNS, e-mail e certificados. Desligado por padrão (NITROUS_CONSOLE_DNS): sem a chave, nenhuma consulta sai do
// servidor. O DNS vem de um resolvedor trocável (os testes usam um falso) e a validade do domínio vem do registro (RDAP).
// O que não deu para consultar aparece como «sem informação», nunca como correto nem como ausente.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/rede"
)

const (
	validadeDominio = time.Hour
	prazoDominio    = 10 * time.Second

	dnsOk         = "ok"
	dnsAtencao    = "atencao"
	dnsAusente    = "ausente"
	dnsSemInfo    = "sem_informacao"
	areaDoDominio = "dominio"
	// o certificado já tem o próprio alerta (vencimentos da VPS); aqui é o registro do domínio
	diasAvisoDominio  = 30
	diasCriticoRegist = 7
)

// rdapPorFinal: os registros que o console sabe consultar. Outro final de domínio fica sem a data automática.
var rdapPorFinal = []struct{ final, base string }{
	{".br", "https://rdap.registro.br/domain/"},
	{".com", "https://rdap.verisign.com/com/v1/domain/"},
	{".net", "https://rdap.verisign.com/net/v1/domain/"},
}

// ResolvedorDNS é o que o console usa do DNS; *net.Resolver cumpre.
type ResolvedorDNS interface {
	LookupNetIP(ctx context.Context, rede, host string) ([]netip.Addr, error)
	LookupMX(ctx context.Context, nome string) ([]*net.MX, error)
	LookupNS(ctx context.Context, nome string) ([]*net.NS, error)
	LookupTXT(ctx context.Context, nome string) ([]string, error)
}

// ComDNS troca o resolvedor (testes).
func (s *Service) ComDNS(r ResolvedorDNS) *Service { s.dom.resolvedor = r; return s }

type RegistroDNS struct {
	Tipo     string   `json:"tipo" enum:"A/AAAA,NS,MX"`
	Nome     string   `json:"nome"`
	Valores  []string `json:"valores" nullable:"false"`
	Situacao string   `json:"situacao" enum:"ok,ausente,sem_informacao"`
}

type ProtecaoEmail struct {
	Chave    string `json:"chave" enum:"spf,dkim,dmarc"`
	Titulo   string `json:"titulo"`
	Situacao string `json:"situacao" enum:"ok,atencao,ausente,sem_informacao"`
	Detalhe  string `json:"detalhe"`
}

type RegistroDoDominio struct {
	Situacao string     `json:"situacao" enum:"ok,atencao,sem_informacao"`
	VenceEm  *time.Time `json:"vence_em,omitempty"`
	Dias     *int       `json:"dias,omitempty"`
	Detalhe  string     `json:"detalhe"`
}

type DominioConsole struct {
	Ativo        bool               `json:"ativo" doc:"A conferência está ligada e há um domínio informado"`
	Falta        []string           `json:"falta" nullable:"false" doc:"Variáveis que faltam para ligar"`
	Dominio      string             `json:"dominio"`
	VerificadoEm *time.Time         `json:"verificado_em,omitempty"`
	Registros    []RegistroDNS      `json:"registros" nullable:"false"`
	Email        []ProtecaoEmail    `json:"email" nullable:"false"`
	Registro     *RegistroDoDominio `json:"registro,omitempty"`
	Certificados []Vencimento       `json:"certificados" nullable:"false"`
}

type memoriaDominio struct {
	resolvedor ResolvedorDNS
	// rodada deixa uma verificação por vez; mu protege o que segue.
	rodada sync.Mutex
	mu     sync.Mutex
	ultimo *DominioConsole
	// alertas por item conferido: o que não deu para consultar mantém o estado anterior (não «resolve» sozinho)
	alertas map[string]Alerta
	// conferidos são os itens da última conferência; confirmados, os que já responderam corretos nesta execução
	conferidos, confirmados map[string]bool
	// venceEm é a última data do registro que veio: uma falha de consulta depois dela não volta à data informada à mão
	venceEm *time.Time
}

func (s *Service) faltaDoDominio() []string {
	falta := []string{}
	if !s.cfg.DNS {
		falta = append(falta, "NITROUS_CONSOLE_DNS")
	}
	if s.cfg.Dominio == "" {
		falta = append(falta, "NITROUS_CONSOLE_DOMINIO")
	}
	return falta
}

// dominioVazio é a resposta de quem não ligou a conferência: nenhum valor inventado.
func dominioVazio(falta []string, nome string) DominioConsole {
	return DominioConsole{Falta: falta, Dominio: nome, Registros: []RegistroDNS{}, Email: []ProtecaoEmail{}, Certificados: []Vencimento{}}
}

// Dominio é a tela do console: usa a última verificação, se ela tiver menos de uma hora.
func (s *Service) Dominio(ctx context.Context) (DominioConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return DominioConsole{}, err
	}
	falta := s.faltaDoDominio()
	if len(falta) > 0 {
		out := dominioVazio(falta, s.cfg.Dominio)
		out.Certificados = s.certificados(ctx)
		return out, nil
	}
	if err := s.VerificarDominio(ctx); err != nil {
		return DominioConsole{}, err
	}
	s.dom.mu.Lock()
	defer s.dom.mu.Unlock()
	if s.dom.ultimo == nil {
		return dominioVazio(falta, s.cfg.Dominio), nil
	}
	return *s.dom.ultimo, nil
}

// certificados são os TLS dos endereços públicos do sistema (a mesma leitura da tela da VPS).
func (s *Service) certificados(ctx context.Context) []Vencimento {
	out := []Vencimento{}
	for _, v := range s.vencimentos(ctx, map[string]string{}) {
		if strings.HasPrefix(v.Chave, "tls:") {
			out = append(out, v)
		}
	}
	return out
}

// VerificarDominio faz a conferência quando a anterior venceu. Desligada (padrão), não consulta nada.
func (s *Service) VerificarDominio(ctx context.Context) error {
	if len(s.faltaDoDominio()) > 0 {
		return nil
	}
	m := &s.dom
	m.rodada.Lock()
	defer m.rodada.Unlock()
	m.mu.Lock()
	recente := m.ultimo != nil && s.Now().Sub(*m.ultimo.VerificadoEm) < validadeDominio
	m.mu.Unlock()
	if recente {
		return nil
	}
	// o dono fechar a tela não pode virar «sem informação» guardado por uma hora
	ctx, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoDominio)
	defer cancela()
	nome := s.cfg.Dominio
	agora := s.Now()
	out := dominioVazio([]string{}, nome)
	out.Ativo, out.VerificadoEm = true, &agora
	out.Registros = s.registrosDNS(ctx, nome)
	out.Email = []ProtecaoEmail{s.spf(ctx, nome), s.dkim(ctx, nome), s.dmarc(ctx, nome)}
	reg := s.registroDoDominio(ctx, nome)
	out.Registro = &reg
	out.Certificados = s.certificados(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ultimo = &out
	m.guardarAlertas(out)
	return nil
}

func (m *memoriaDominio) guardarAlertas(d DominioConsole) {
	if m.alertas == nil {
		m.alertas, m.confirmados = map[string]Alerta{}, map[string]bool{}
	}
	m.conferidos = map[string]bool{}
	por := func(item, situacao, nivel, titulo, detalhe string) {
		m.conferidos[item] = true
		switch situacao {
		case dnsSemInfo:
		case dnsOk:
			delete(m.alertas, item)
			m.confirmados[item] = true
		default:
			delete(m.confirmados, item)
			m.alertas[item] = Alerta{Nivel: nivel, Area: areaDoDominio, Titulo: titulo, Chave: item, Detalhe: detalhe}
		}
	}
	for _, r := range d.Registros {
		// só o endereço do próprio domínio e dos aplicativos: sem MX ou NS próprio não é defeito de um subdomínio
		if r.Tipo == "A/AAAA" && r.Nome != d.Dominio {
			por("endereco:"+r.Nome, r.Situacao, "critico", "Endereço sem resposta no DNS: "+r.Nome, "Quem acessa o sistema por este endereço não o encontra.")
		}
	}
	for _, e := range d.Email {
		titulo := e.Titulo + " do domínio de e-mail ausente"
		if e.Situacao == dnsAtencao {
			titulo = e.Titulo + " do domínio de e-mail exige revisão"
		}
		por("email:"+e.Chave, e.Situacao, "atencao", titulo, e.Detalhe)
	}
	if r := d.Registro; r != nil {
		if r.VenceEm != nil {
			m.venceEm = r.VenceEm
		}
		nivel := "atencao"
		if r.Dias != nil && *r.Dias < diasCriticoRegist {
			nivel = "critico"
		}
		por("registro", r.Situacao, nivel, "Registro do domínio próximo do vencimento", r.Detalhe)
	}
}

// alertaDoDominioEncerrado diz se um alerta do domínio, enviado antes, pode ser dado por resolvido. A memória começa vazia a cada
// reinício: só se resolve o item que respondeu correto nesta execução (ou que saiu da configuração). Desligada a conferência, tudo.
func (s *Service) alertaDoDominioEncerrado() func(chave string) bool {
	if len(s.faltaDoDominio()) > 0 {
		return func(string) bool { return true }
	}
	s.dom.mu.Lock()
	defer s.dom.mu.Unlock()
	pendentes := map[string]bool{}
	for item := range s.dom.conferidos {
		if !s.dom.confirmados[item] {
			pendentes[chaveAlerta(Alerta{Area: areaDoDominio, Chave: item})] = true
		}
	}
	conferiu := s.dom.conferidos != nil
	return func(chave string) bool { return conferiu && !pendentes[chave] }
}

// registroAutomatico é a data de vencimento vinda do registro do domínio, que substitui a informada à mão. pendente: a conferência está
// ligada e ainda não rodou, então a data à mão não pode gerar alerta.
func (s *Service) registroAutomatico() (venceEm *time.Time, pendente bool) {
	if len(s.faltaDoDominio()) > 0 || enderecoRDAP(s.cfg.Dominio) == "" {
		return nil, false
	}
	s.dom.mu.Lock()
	defer s.dom.mu.Unlock()
	return s.dom.venceEm, s.dom.ultimo == nil
}

func enderecoRDAP(nome string) string {
	for _, r := range rdapPorFinal {
		if strings.HasSuffix(nome, r.final) {
			return r.base + url.PathEscape(nome)
		}
	}
	return ""
}

// alertasDominio lê só a memória: o resumo e os alertas não esperam DNS.
func (s *Service) alertasDominio() []Alerta {
	if len(s.faltaDoDominio()) > 0 {
		return nil
	}
	s.dom.mu.Lock()
	defer s.dom.mu.Unlock()
	chaves := make([]string, 0, len(s.dom.alertas))
	for k := range s.dom.alertas {
		chaves = append(chaves, k)
	}
	slices.Sort(chaves)
	out := make([]Alerta, 0, len(chaves))
	for _, k := range chaves {
		out = append(out, s.dom.alertas[k])
	}
	return out
}

// consultar repete uma vez a consulta que falhou por instabilidade; «não existe» é resposta, não falha.
func consultar[T any](ctx context.Context, f func(context.Context) ([]T, error)) (valores []T, situacao string) {
	for tentativa := 0; ; tentativa++ {
		v, err := f(ctx)
		if err == nil {
			if len(v) == 0 {
				return nil, dnsAusente
			}
			return v, dnsOk
		}
		var de *net.DNSError
		if errors.As(err, &de) && de.IsNotFound {
			return nil, dnsAusente
		}
		if tentativa > 0 || espera.Dormir(ctx, 200*time.Millisecond) != nil {
			return nil, dnsSemInfo
		}
	}
}

func hostDe(endereco string) string {
	u, err := url.Parse(endereco)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (s *Service) registrosDNS(ctx context.Context, nome string) []RegistroDNS {
	r := s.dom.resolvedor
	out := []RegistroDNS{}
	vistos := map[string]bool{}
	for _, h := range []string{nome, hostDe(s.appURL), s.cfg.Host} {
		if h == "" || vistos[h] || (h != nome && !strings.HasSuffix(h, "."+nome)) {
			continue
		}
		vistos[h] = true
		ips, sit := consultar(ctx, func(ctx context.Context) ([]netip.Addr, error) { return r.LookupNetIP(ctx, "ip", h) })
		reg := RegistroDNS{Tipo: "A/AAAA", Nome: h, Valores: []string{}, Situacao: sit}
		for _, ip := range ips {
			reg.Valores = append(reg.Valores, ip.Unmap().String())
		}
		slices.Sort(reg.Valores)
		out = append(out, reg)
	}
	ns, sit := consultar(ctx, func(ctx context.Context) ([]*net.NS, error) { return r.LookupNS(ctx, nome) })
	reg := RegistroDNS{Tipo: "NS", Nome: nome, Valores: []string{}, Situacao: sit}
	for _, n := range ns {
		reg.Valores = append(reg.Valores, strings.TrimSuffix(n.Host, "."))
	}
	slices.Sort(reg.Valores)
	out = append(out, reg)
	mx, sit := consultar(ctx, func(ctx context.Context) ([]*net.MX, error) { return r.LookupMX(ctx, nome) })
	reg = RegistroDNS{Tipo: "MX", Nome: nome, Valores: []string{}, Situacao: sit}
	for _, n := range mx {
		reg.Valores = append(reg.Valores, strings.TrimSuffix(n.Host, "."))
	}
	return append(out, reg)
}

// txtCom devolve os TXT do nome que começam pelo prefixo.
func (s *Service) txtCom(ctx context.Context, nome, prefixo string) ([]string, string) {
	txt, sit := consultar(ctx, func(ctx context.Context) ([]string, error) { return s.dom.resolvedor.LookupTXT(ctx, nome) })
	if sit != dnsOk {
		return nil, sit
	}
	achados := []string{}
	for _, t := range txt {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), prefixo) {
			achados = append(achados, strings.TrimSpace(t))
		}
	}
	if len(achados) == 0 {
		return nil, dnsAusente
	}
	return achados, dnsOk
}

const msgSemConsulta = "Não foi possível consultar o DNS agora."

func (s *Service) spf(ctx context.Context, nome string) ProtecaoEmail {
	p := ProtecaoEmail{Chave: "spf", Titulo: "SPF"}
	v, sit := s.txtCom(ctx, nome, "v=spf1")
	p.Situacao = sit
	switch {
	case sit == dnsSemInfo:
		p.Detalhe = msgSemConsulta
	case sit == dnsAusente:
		p.Detalhe = "Sem SPF, outros servidores não sabem quem pode enviar e-mail por este domínio."
	case len(v) > 1:
		p.Situacao, p.Detalhe = dnsAtencao, "Há mais de um registro SPF, o que invalida todos."
	case slices.ContainsFunc(strings.Fields(strings.ToLower(v[0])), func(t string) bool { return t == "all" || t == "+all" || t == "?all" }):
		p.Situacao, p.Detalhe = dnsAtencao, "O registro autoriza o envio por qualquer servidor (all, +all ou ?all)."
	default:
		p.Detalhe = v[0]
	}
	return p
}

func (s *Service) dmarc(ctx context.Context, nome string) ProtecaoEmail {
	p := ProtecaoEmail{Chave: "dmarc", Titulo: "DMARC"}
	v, sit := s.txtCom(ctx, "_dmarc."+nome, "v=dmarc1")
	p.Situacao = sit
	switch {
	case sit == dnsSemInfo:
		p.Detalhe = msgSemConsulta
	case sit == dnsAusente:
		p.Detalhe = "Sem DMARC, mensagens falsas em nome do domínio não são recusadas."
	default:
		p.Detalhe = v[0]
		if strings.Contains(strings.ReplaceAll(strings.ToLower(v[0]), " ", ""), ";p=none") {
			p.Situacao, p.Detalhe = dnsAtencao, "A política é de monitoramento (p=none): mensagens falsas ainda são entregues."
		}
	}
	return p
}

// dkim confere os seletores configurados; basta um deles ter a chave pública.
func (s *Service) dkim(ctx context.Context, nome string) ProtecaoEmail {
	p := ProtecaoEmail{Chave: "dkim", Titulo: "DKIM", Situacao: dnsAusente}
	semConsulta := false
	for _, sel := range s.cfg.DKIMSeletores {
		txt, sit := consultar(ctx, func(ctx context.Context) ([]string, error) {
			return s.dom.resolvedor.LookupTXT(ctx, sel+"._domainkey."+nome)
		})
		semConsulta = semConsulta || sit == dnsSemInfo
		for _, t := range txt {
			// «p=» vazio é chave revogada
			for _, parte := range strings.Split(t, ";") {
				if k, v, ok := strings.Cut(strings.TrimSpace(parte), "="); ok && k == "p" && strings.TrimSpace(v) != "" {
					p.Situacao, p.Detalhe = dnsOk, "Chave publicada no seletor "+sel+"."
					return p
				}
			}
		}
	}
	if semConsulta {
		p.Situacao, p.Detalhe = dnsSemInfo, msgSemConsulta
		return p
	}
	p.Detalhe = "Nenhuma chave nos seletores conferidos (" + strings.Join(s.cfg.DKIMSeletores, ", ") + ")."
	return p
}

func (s *Service) registroDoDominio(ctx context.Context, nome string) RegistroDoDominio {
	semData := func(d string) RegistroDoDominio { return RegistroDoDominio{Situacao: dnsSemInfo, Detalhe: d} }
	endereco := enderecoRDAP(nome)
	if endereco == "" {
		return semData("O registro deste final de domínio não é consultado automaticamente. Informe a data na tela «VPS e serviços».")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endereco, nil)
	if err != nil {
		return semData("Não foi possível consultar o registro do domínio.")
	}
	req.Header.Set("User-Agent", "console-dominio")
	req.Header.Set("Accept", "application/rdap+json")
	res, err := s.httpCli.Do(req)
	if err != nil {
		return semData("Não foi possível consultar o registro do domínio.")
	}
	defer res.Body.Close()
	var r struct {
		Events []struct {
			Acao string    `json:"eventAction"`
			Data time.Time `json:"eventDate"`
		} `json:"events"`
	}
	if res.StatusCode != http.StatusOK || rede.LerJSON(res.Body, 1<<20, &r) != nil {
		return semData("O registro do domínio não respondeu com os dados.")
	}
	for _, e := range r.Events {
		if e.Acao != "expiration" || e.Data.IsZero() {
			continue
		}
		em, dias := e.Data, diasAte(e.Data, s.Now())
		out := RegistroDoDominio{Situacao: dnsOk, VenceEm: &em, Dias: &dias, Detalhe: "Registrado até " + br.DataBRDe(em.In(br.Local())) + "."}
		if dias < diasAvisoDominio {
			out.Situacao = dnsAtencao
		}
		return out
	}
	return semData("O registro do domínio não informou a data de vencimento.")
}
