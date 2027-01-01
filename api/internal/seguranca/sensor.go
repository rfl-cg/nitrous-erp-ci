package seguranca

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// Limiares dos sensores. Contam na memória (a produção roda uma instância só), com os mesmos contadores do limite de
// tentativas (platform/limite). Cada fato avisa uma vez por janela; o banco ainda garante isso entre instâncias.
const (
	FalhasPorConta = 5  // senhas erradas da mesma conta na janela
	FalhasPorIP    = 10 // senhas erradas da mesma rede na janela
	JanelaLogin    = 15 * time.Minute
	NegadosPorHora = 100 // respostas 401 sem autenticação do mesmo IP numa hora
	maxContasPorIP = 20  // contas lembradas por IP (limita a memória)
	vagasSensor    = 16  // trabalhos de alerta simultâneos; o resto é descartado e registrado no log
	// TetoChaves é quantas chaves (IP, e-mail de quem errou a senha) cada contador guarda na memória; passando disso, as
	// mais antigas saem. Sem isto, quem troca de IP ou de e-mail a cada tentativa encheria a memória do servidor.
	TetoChaves = 100_000
	// TetoRedes é quantos IPs o sensor lembra (para achar as empresas que cada um tocou); passando disso, o mais antigo sai.
	TetoRedes = 10_000
)

// lembrancas guarda valores por chave com teto: ao encher, sai a chave mais antiga (nunca esvazia tudo de uma vez, o que
// deixaria o atacante recomeçar do zero).
type lembrancas[V any] struct {
	m     map[string]V
	ordem []string
	teto  int
}

func novasLembrancas[V any](teto int) *lembrancas[V] {
	return &lembrancas[V]{m: map[string]V{}, teto: teto}
}

// obter devolve o valor da chave; se não houver, cria com novo(), tirando a chave mais antiga quando passa do teto.
func (l *lembrancas[V]) obter(k string, novo func() V) V {
	if v, ok := l.m[k]; ok {
		return v
	}
	for len(l.m) >= l.teto && len(l.ordem) > 0 {
		delete(l.m, l.ordem[0])
		l.ordem = l.ordem[1:]
	}
	if len(l.ordem) == 0 {
		l.ordem = nil // solta o vetor antigo
	}
	v := novo()
	l.m[k] = v
	l.ordem = append(l.ordem, k)
	return v
}

// Sensor detecta os fatos que não nascem de uma gravação da empresa (login e rotas negadas). Todos os métodos voltam na hora:
// a contagem é em memória e o resto (achar a empresa, gravar, entregar) roda em segundo plano.
type Sensor struct {
	s *Service

	falhaConta, falhaIP, negados             *limite.Limitador
	avisaConta, avisaIP, avisaBloq, avisaNeg *limite.Limitador

	mu       sync.Mutex
	contasIP *lembrancas[map[string]struct{}] // IP → e-mails que errou a senha (para achar as empresas)
	empresas *lembrancas[map[uuid.UUID]time.Time]

	vagas chan struct{}
	wg    sync.WaitGroup
	// Agora é o relógio dos contadores (os testes o trocam).
	Agora func() time.Time
}

func NovoSensor(s *Service) *Sensor {
	z := &Sensor{s: s, contasIP: novasLembrancas[map[string]struct{}](TetoRedes), empresas: novasLembrancas[map[uuid.UUID]time.Time](TetoRedes), vagas: make(chan struct{}, vagasSensor), Agora: time.Now}
	// o limitador deixa passar max eventos e recusa o seguinte: o que recusa é o que cruzou o limiar
	z.falhaConta = limite.NovoLimitador(FalhasPorConta-1, JanelaLogin)
	z.falhaIP = limite.NovoLimitador(FalhasPorIP-1, JanelaLogin)
	z.negados = limite.NovoLimitador(NegadosPorHora-1, time.Hour)
	z.avisaConta = limite.NovoLimitador(1, JanelaLogin)
	z.avisaIP = limite.NovoLimitador(1, JanelaLogin)
	z.avisaBloq = limite.NovoLimitador(1, JanelaLogin)
	z.avisaNeg = limite.NovoLimitador(1, time.Hour)
	for _, l := range []*limite.Limitador{z.falhaConta, z.falhaIP, z.negados, z.avisaConta, z.avisaIP, z.avisaBloq, z.avisaNeg} {
		l.Teto = TetoChaves
	}
	return z
}

// ComRelogio troca o relógio de todos os contadores (testes).
func (z *Sensor) ComRelogio(f func() time.Time) {
	z.Agora = f
	for _, l := range []*limite.Limitador{z.falhaConta, z.falhaIP, z.negados, z.avisaConta, z.avisaIP, z.avisaBloq, z.avisaNeg} {
		l.Agora = f
	}
}

// Esperar bloqueia até os trabalhos em segundo plano terminarem (testes e desligamento).
func (z *Sensor) Esperar() { z.wg.Wait() }

// segundoPlano roda fn fora da resposta. Com a fila cheia o trabalho é descartado e solta() devolve o «já avisei nesta
// janela», para o próximo evento do mesmo fato tentar de novo em vez de o alerta se perder.
func (z *Sensor) segundoPlano(ctx context.Context, oque string, solta func(), fn func(context.Context) error) {
	select {
	case z.vagas <- struct{}{}:
	default:
		slog.WarnContext(ctx, "segurança: fila de alertas cheia; alerta descartado", "oque", oque)
		if solta != nil {
			solta()
		}
		return
	}
	ctx = context.WithoutCancel(ctx)
	z.wg.Add(1)
	jobs.Go(ctx, "segurança: sensor", func() {
		defer z.wg.Done()
		defer func() { <-z.vagas }()
		defer jobs.Proteger(ctx, "segurança: pânico no sensor", nil, "oque", oque)
		ctx, cancela := context.WithTimeout(ctx, 30*time.Second)
		defer cancela()
		if err := fn(ctx); err != nil {
			slogErro(ctx, oque, err)
		}
	})
}

// LoginFalhou conta uma senha errada (do e-mail e do IP da requisição) e avisa, uma vez por janela, ao cruzar o limiar.
func (z *Sensor) LoginFalhou(ctx context.Context, email string) {
	e, ip := texto.NormalizarEmail(email), authctx.IP(ctx)
	if e == "" {
		return
	}
	if ip != "" {
		z.lembrar(ip, e)
	}
	if _, ok := z.falhaConta.Permitir(e); !ok {
		if _, primeira := z.avisaConta.Permitir(e); primeira {
			z.segundoPlano(ctx, "alerta de força bruta na conta", func() { z.avisaConta.Zerar(e) }, func(ctx context.Context) error { return z.alertaConta(ctx, e, ip, LoginForcaBruta) })
		}
	}
	if ip == "" {
		return
	}
	if _, ok := z.falhaIP.Permitir(ip); !ok {
		if _, primeira := z.avisaIP.Permitir(ip); primeira {
			z.segundoPlano(ctx, "alerta de força bruta da rede", func() { z.avisaIP.Zerar(ip) }, func(ctx context.Context) error { return z.alertaRede(ctx, ip) })
		}
	}
}

// LoginBloqueado avisa que o limite de tentativas travou a entrada da conta (a resposta foi 429).
func (z *Sensor) LoginBloqueado(ctx context.Context, email string) {
	e, ip := texto.NormalizarEmail(email), authctx.IP(ctx)
	if e == "" {
		return
	}
	if _, primeira := z.avisaBloq.Permitir(e); primeira {
		z.segundoPlano(ctx, "alerta de entrada bloqueada", func() { z.avisaBloq.Zerar(e) }, func(ctx context.Context) error { return z.alertaConta(ctx, e, ip, LoginBloqueado) })
	}
}

// Negado conta um 401 de quem não se autenticou (sem token ou token inválido; 403 e sessão vencida não entram) do IP da requisição; ao cruzar o limiar avisa as empresas que esse IP tocou.
func (z *Sensor) Negado(ctx context.Context, status int) {
	ip := authctx.IP(ctx)
	if ip == "" {
		return
	}
	var tenant uuid.UUID
	if p, ok := authctx.From(ctx); ok {
		tenant = p.TenantID
	}
	if tenant != uuid.Nil {
		z.lembrarEmpresa(ip, tenant)
	}
	if _, ok := z.negados.Permitir(ip); ok {
		return
	}
	if _, primeira := z.avisaNeg.Permitir(ip); !primeira {
		return
	}
	z.segundoPlano(ctx, "alerta de varredura", func() { z.avisaNeg.Zerar(ip) }, func(ctx context.Context) error {
		empresas, err := z.empresasDoIP(ctx, ip)
		if err != nil {
			return err
		}
		if len(empresas) == 0 {
			slog.WarnContext(ctx, "segurança: muitos 401 de um IP sem empresa conhecida", "rede", rede.MascararIP(ip))
		}
		for _, t := range empresas {
			z.s.Alertar(ctx, t, Alerta{Limitar: true, Tipo: VarreduraDeRotas, Chave: "rede:" + hash16(redeDe(ip)),
				Texto:   fmt.Sprintf("A rede %s recebeu mais de %d tentativas de acesso sem login válido (401) em uma hora. Isso costuma indicar varredura de rotas ou tentativa de adivinhar chaves.", rede.MascararIP(ip), NegadosPorHora),
				Detalhe: map[string]any{"limite_por_hora": NegadosPorHora}, IP: ip})
		}
		return nil
	})
}

func (z *Sensor) lembrar(ip, email string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	m := z.contasIP.obter(ip, func() map[string]struct{} { return map[string]struct{}{} })
	if len(m) < maxContasPorIP {
		m[email] = struct{}{}
	}
}

func (z *Sensor) lembrarEmpresa(ip string, t uuid.UUID) {
	z.mu.Lock()
	defer z.mu.Unlock()
	m := z.empresas.obter(ip, func() map[uuid.UUID]time.Time { return map[uuid.UUID]time.Time{} })
	if len(m) < maxContasPorIP {
		m[t] = z.Agora()
	}
}

// empresasDoIP junta as empresas das contas em que o IP errou a senha com as que ele tocou autenticado.
func (z *Sensor) empresasDoIP(ctx context.Context, ip string) ([]uuid.UUID, error) {
	z.mu.Lock()
	emails := make([]string, 0, len(z.contasIP.m[ip]))
	for e := range z.contasIP.m[ip] {
		emails = append(emails, e)
	}
	vistas := map[uuid.UUID]bool{}
	for t := range z.empresas.m[ip] {
		vistas[t] = true
	}
	z.mu.Unlock()
	if len(emails) > 0 {
		err := z.s.db.SysTx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT DISTINCT tenant_id FROM users WHERE lower(email) = ANY($1)`, emails)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			for _, id := range ids {
				vistas[id] = true
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	out := make([]uuid.UUID, 0, len(vistas))
	for t := range vistas {
		out = append(out, t)
	}
	return out, nil
}

type contaAlvo struct {
	tenant, id uuid.UUID
	nome       string
}

func (z *Sensor) contaDe(ctx context.Context, email string) (contaAlvo, bool, error) {
	var c contaAlvo
	err := z.s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id, nome FROM users WHERE lower(email) = $1`, email).Scan(&c.tenant, &c.id, &c.nome)
	})
	if err == pgx.ErrNoRows {
		return c, false, nil // e-mail que não existe: nenhuma empresa para avisar
	}
	return c, err == nil, err
}

func (z *Sensor) alertaConta(ctx context.Context, email, ip, tipo string) error {
	c, ok, err := z.contaDe(ctx, email)
	if err != nil || !ok {
		return err
	}
	a := Alerta{Tipo: tipo, Chave: "conta:" + c.id.String(), UserID: c.id, IP: ip, Detalhe: map[string]any{"conta": c.nome}}
	if tipo == LoginBloqueado {
		a.Titulo = "Entrada bloqueada: " + c.nome
		a.Texto = fmt.Sprintf("O limite de tentativas bloqueou o acesso à conta de %s após várias senhas incorretas. A tentativa partiu da rede %s. Caso o usuário não a reconheça, oriente-o a alterar a senha.", c.nome, orRede(ip))
	} else {
		a.Titulo = "Senhas incorretas na conta de " + c.nome
		a.Texto = fmt.Sprintf("Houve %d tentativas de entrar na conta de %s com senha incorreta em %d minutos, a partir da rede %s. Caso o usuário não reconheça as tentativas, solicite a alteração da senha e a ativação da verificação em duas etapas.", FalhasPorConta, c.nome, int(JanelaLogin.Minutes()), orRede(ip))
		a.Detalhe["tentativas"] = FalhasPorConta
	}
	z.s.Alertar(ctx, c.tenant, a)
	return nil
}

func (z *Sensor) alertaRede(ctx context.Context, ip string) error {
	empresas, err := z.empresasDoIP(ctx, ip)
	if err != nil {
		return err
	}
	for _, t := range empresas {
		z.s.Alertar(ctx, t, Alerta{Limitar: true, Tipo: LoginForcaBruta, Chave: "rede:" + hash16(redeDe(ip)), IP: ip,
			Titulo:  "Várias senhas incorretas a partir de uma mesma rede",
			Texto:   fmt.Sprintf("A rede %s registrou %d senhas incorretas em %d minutos, em contas desta empresa e possivelmente de outras. Se a rede não pertence à equipe, trata-se de tentativa de invasão.", orRede(ip), FalhasPorIP, int(JanelaLogin.Minutes())),
			Detalhe: map[string]any{"tentativas": FalhasPorIP}})
	}
	return nil
}

func orRede(ip string) string {
	if m := rede.MascararIP(ip); m != "" {
		return m
	}
	return "desconhecida"
}

// ---------- Aparelho novo de administrador ----------

const maxAparelhos = 20 // por pessoa; o mais antigo sai quando passa disso

// Entrou registra a entrada de uma sessão aberta. Só administradores são acompanhados. Na primeira entrada da pessoa o
// aparelho vira a referência, sem alerta; depois, uma rede ou navegador nunca visto gera o alerta.
func (z *Sensor) Entrou(ctx context.Context, tenant, uid uuid.UUID, nome string, perfis []string) {
	if !(authctx.Principal{Perms: perfis}).Can(PermAdmin) {
		return
	}
	ip, ua := authctx.IP(ctx), authctx.UserAgent(ctx)
	rede := redeDe(ip)
	if rede == "" {
		return
	}
	nav := familiaNavegador(ua)
	z.segundoPlano(ctx, "conferir o aparelho do administrador", nil, func(ctx context.Context) error {
		return z.s.ConferirAparelho(ctx, tenant, uid, nome, ip, nav)
	})
}

// ConferirAparelho grava o aparelho e, se for novo para uma pessoa que já tinha algum, alerta. Público para os testes.
func (s *Service) ConferirAparelho(ctx context.Context, tenant, uid uuid.UUID, nome, ip, navegador string) error {
	impressao := hash16(uid.String() + "|" + redeDe(ip) + "|" + navegador)
	pctx := authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Segurança", Tipo: "sistema", Canal: "agendador"})
	return s.db.Tx(pctx, func(tx pgx.Tx) error {
		var antes int
		if err := tx.QueryRow(pctx, `SELECT count(*) FROM seguranca_dispositivos WHERE user_id = $1`, uid).Scan(&antes); err != nil {
			return err
		}
		var novo bool
		if err := tx.QueryRow(pctx, `INSERT INTO seguranca_dispositivos (id, tenant_id, user_id, impressao, rede, navegador) VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (user_id, impressao) DO UPDATE SET ultimo_em = now() RETURNING (xmax = 0)`, uuid.Must(uuid.NewV7()), uid, impressao, rede.MascararIP(ip), navegador).Scan(&novo); err != nil {
			return err
		}
		if _, err := tx.Exec(pctx, `DELETE FROM seguranca_dispositivos WHERE user_id = $1 AND id NOT IN (SELECT id FROM seguranca_dispositivos WHERE user_id = $1 ORDER BY ultimo_em DESC LIMIT $2)`, uid, maxAparelhos); err != nil {
			return err
		}
		if !novo || antes == 0 {
			return nil
		}
		_, err := Registrar(pctx, tx, Alerta{Tipo: LoginAparelhoNovo, Chave: "aparelho:" + impressao, UserID: uid, IP: ip,
			Titulo:  "Entrada de um aparelho novo: " + nome,
			Texto:   fmt.Sprintf("%s acessou por uma rede ou navegador ainda não utilizado: %s, rede %s. Caso o usuário não reconheça o acesso, altere a senha dele e encerre as sessões.", nome, navegador, orRede(ip)),
			Detalhe: map[string]any{"conta": nome, "navegador": navegador}})
		return err
	})
}
