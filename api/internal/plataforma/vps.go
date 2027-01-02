package plataforma

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/migrations"
)

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// clienteHTTP não segue redirecionamento: o coletor e o proxy do Docker são locais e não redirecionam (SEG-31).
func clienteHTTP() httpDoer {
	return &http.Client{Timeout: 6 * time.Second, CheckRedirect: rede.SemRedirecionar}
}

// ---------- Coletor da VPS (CD-03) ----------

// coletor lê o /proc do host (montado só para leitura) e mede o disco. Não escreve nada e não usa o socket do Docker (só o proxy de leitura).
type coletor struct {
	cfg config.Console
	mu  sync.Mutex

	prevCPU   [2]uint64 // total, ocioso
	prevCPUOk bool
	prevNuc   [][2]uint64 // o mesmo par, por núcleo

	ultimaCPU  float64 // último resultado, repetido quando o intervalo é curto demais
	ultimosNuc []float64

	prevRx    uint64
	prevTx    uint64
	prevNetAt time.Time

	// espaço em disco (disco_espaco.go): onde a API guarda os arquivos enviados e a última medida deles
	uploadDir, storageDriver string
	envios                   cachePasta
}

// AmostraVPS é uma leitura da VPS.
type AmostraVPS struct {
	Disponivel bool      `json:"disponivel" doc:"Falso quando o /proc do host não está montado (dev, testes)"`
	ColetadoEm time.Time `json:"coletado_em"`
	CPUPct     float64   `json:"cpu_pct"`
	Nucleos    int       `json:"nucleos"`
	NucleosPct []float64 `json:"nucleos_pct" doc:"Uso de cada núcleo agora, em %; vazio sem leitura"`
	MemTotal   int64     `json:"mem_total"`
	MemUsada   int64     `json:"mem_usada"`
	DiscoTotal int64     `json:"disco_total"`
	DiscoUsado int64     `json:"disco_usado"`
	Load1      float64   `json:"load1"`
	RedeRxBps  int64     `json:"rede_rx_bps"`
	RedeTxBps  int64     `json:"rede_tx_bps"`
	UptimeSeg  int64     `json:"uptime_seg"`
}

func (a AmostraVPS) MemPct() float64 {
	if a.MemTotal <= 0 {
		return 0
	}
	return float64(a.MemUsada) / float64(a.MemTotal) * 100
}

func (a AmostraVPS) DiscoPct() float64 {
	if a.DiscoTotal <= 0 {
		return 0
	}
	return float64(a.DiscoUsado) / float64(a.DiscoTotal) * 100
}

func lerArquivo(dir, nome string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, nome)) }

// leituraCPU são os contadores do /proc/stat: o par (total, ocioso) da máquina e o de cada núcleo, na ordem do arquivo.
type leituraCPU struct {
	geral   [2]uint64
	nucleos [][2]uint64
}

func lerCPU(dir string) (l leituraCPU, err error) {
	f, err := os.Open(filepath.Join(dir, "stat"))
	if err != nil {
		return l, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		campos := strings.Fields(sc.Text())
		if len(campos) < 5 || !strings.HasPrefix(campos[0], "cpu") {
			continue
		}
		var par [2]uint64
		for i, c := range campos[1:] {
			if i >= 8 {
				break
			}
			n, _ := strconv.ParseUint(c, 10, 64)
			par[0] += n
			if i == 3 || i == 4 { // idle + iowait
				par[1] += n
			}
		}
		if campos[0] == "cpu" {
			l.geral = par
		} else {
			l.nucleos = append(l.nucleos, par)
		}
	}
	if l.geral[0] == 0 {
		return l, errors.New("stat sem a linha cpu")
	}
	return l, nil
}

// usoCPU é a parte do intervalo entre duas leituras em que o processador trabalhou, de 0 a 100.
func usoCPU(antes, agora [2]uint64) float64 {
	if agora[0] <= antes[0] {
		return 0
	}
	dt, di := float64(agora[0]-antes[0]), float64(agora[1])-float64(antes[1])
	return min(100, max(0, (1-di/dt)*100))
}

func lerMeminfo(dir string) (total, disponivel int64, err error) {
	b, err := lerArquivo(dir, "meminfo")
	if err != nil {
		return 0, 0, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		campos := strings.Fields(l)
		if len(campos) < 2 {
			continue
		}
		kb, _ := strconv.ParseInt(campos[1], 10, 64)
		switch campos[0] {
		case "MemTotal:":
			total = kb * 1024
		case "MemAvailable:":
			disponivel = kb * 1024
		}
	}
	if total == 0 {
		return 0, 0, errors.New("meminfo sem MemTotal")
	}
	return total, disponivel, nil
}

func lerRede(dir string) (rx, tx uint64) {
	b, err := lerArquivo(dir, "net/dev")
	if err != nil {
		return 0, 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		i := strings.Index(l, ":")
		if i < 0 {
			continue
		}
		nome := strings.TrimSpace(l[:i])
		if nome == "lo" || strings.HasPrefix(nome, "veth") || strings.HasPrefix(nome, "docker") || strings.HasPrefix(nome, "br-") {
			continue
		}
		c := strings.Fields(l[i+1:])
		if len(c) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(c[0], 10, 64)
		t, _ := strconv.ParseUint(c[8], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx
}

// Coletar lê a VPS agora. Sem o /proc do host montado, devolve Disponivel=false.
func (c *coletor) Coletar(ctx context.Context, now time.Time) AmostraVPS {
	a := AmostraVPS{ColetadoEm: now, NucleosPct: []float64{}}
	dir := c.cfg.ProcDir
	if dir == "" {
		return a
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cpu, err := lerCPU(dir)
	if err != nil {
		slog.WarnContext(ctx, "console: leitura do /proc do host", "err", err)
		return a
	}
	if !c.prevCPUOk {
		// sem leitura anterior: espera um instante para ter um intervalo
		c.mu.Unlock()
		esperouErr := espera.Dormir(ctx, 250*time.Millisecond) // cancelamento (desligamento) pula a segunda leitura
		c.mu.Lock()
		depois, err := lerCPU(dir)
		if esperouErr == nil && err == nil {
			c.prevCPU, c.prevNuc, c.prevCPUOk = cpu.geral, cpu.nucleos, true
			cpu = depois
		}
	}
	// Duas leituras quase juntas (tela e coleta do minuto) dão 0% ou 100%: com menos de ~100 ms de processador desde a anterior,
	// vale o último resultado e a base não anda.
	if c.prevCPUOk && cpu.geral[0] >= c.prevCPU[0] && cpu.geral[0]-c.prevCPU[0] < uint64(10*len(cpu.nucleos)) {
		a.CPUPct = c.ultimaCPU
		a.NucleosPct = append(a.NucleosPct, c.ultimosNuc...)
	} else {
		if c.prevCPUOk {
			a.CPUPct = usoCPU(c.prevCPU, cpu.geral)
			if len(c.prevNuc) == len(cpu.nucleos) {
				for i, n := range cpu.nucleos {
					a.NucleosPct = append(a.NucleosPct, usoCPU(c.prevNuc[i], n))
				}
			}
		}
		c.prevCPU, c.prevNuc, c.prevCPUOk = cpu.geral, cpu.nucleos, true
		c.ultimaCPU, c.ultimosNuc = a.CPUPct, slices.Clone(a.NucleosPct)
	}
	a.Nucleos = len(cpu.nucleos)
	if mt, md, err := lerMeminfo(dir); err == nil {
		a.MemTotal, a.MemUsada = mt, mt-md
	}
	if b, err := lerArquivo(dir, "loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			a.Load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if b, err := lerArquivo(dir, "uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			u, _ := strconv.ParseFloat(f[0], 64)
			a.UptimeSeg = int64(u)
		}
	}
	rx, tx := lerRede(dir)
	if !c.prevNetAt.IsZero() && now.After(c.prevNetAt) && rx >= c.prevRx && tx >= c.prevTx {
		dt := now.Sub(c.prevNetAt).Seconds()
		a.RedeRxBps, a.RedeTxBps = int64(float64(rx-c.prevRx)/dt*8), int64(float64(tx-c.prevTx)/dt*8)
	}
	c.prevRx, c.prevTx, c.prevNetAt = rx, tx, now
	if t, u, ok := medirDisco(c.cfg.DiscoPath); ok {
		a.DiscoTotal, a.DiscoUsado = t, u
	}
	a.Disponivel = true
	return a
}

// ---------- Contêineres (docker-socket-proxy, só leitura) ----------

type Conteiner struct {
	Nome      string    `json:"nome"`
	Imagem    string    `json:"imagem"`
	Versao    string    `json:"versao"`
	Estado    string    `json:"estado" doc:"running, exited, restarting..."`
	Situacao  string    `json:"situacao" doc:"Texto do Docker, ex.: Up 5 hours (healthy)"`
	Saudavel  string    `json:"saude" enum:"ok,atencao,critico"`
	CriadoEm  time.Time `json:"criado_em"`
	Reinicios int       `json:"reinicios"`
	Ha        string    `json:"ha,omitempty" doc:"Há quanto tempo está no estado atual, ex.: há 5 horas; vazio quando o Docker não informa"`
}

type dockerCont struct {
	ID      string   `json:"Id"`
	Names   []string `json:"Names"`
	Image   string   `json:"Image"`
	State   string   `json:"State"`
	Status  string   `json:"Status"`
	Created int64    `json:"Created"`
}

var reVersao = regexp.MustCompile(`:([^:/@]+)$`)

func (s *Service) conteineres(ctx context.Context) (lista []Conteiner, disponivel bool) {
	if s.cfg.DockerURL == "" {
		return []Conteiner{}, false
	}
	u := strings.TrimRight(s.cfg.DockerURL, "/") + "/containers/json?all=1"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	res, err := s.httpCli.Do(req)
	if err != nil {
		slog.WarnContext(ctx, "console: docker-socket-proxy", "err", err)
		return []Conteiner{}, false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		slog.WarnContext(ctx, "console: docker-socket-proxy", "status", res.StatusCode)
		return []Conteiner{}, false
	}
	var cs []dockerCont
	if err := rede.LerJSON(res.Body, 4<<20, &cs); err != nil {
		if errors.Is(err, rede.ErrCorpoGrande) {
			slog.WarnContext(ctx, "console: docker-socket-proxy mandou resposta grande demais", "err", err)
		}
		return []Conteiner{}, false
	}
	out := make([]Conteiner, 0, len(cs))
	for _, c := range cs {
		nome := strings.TrimPrefix(strings.Join(c.Names, ","), "/")
		if i := strings.Index(nome, ","); i >= 0 {
			nome = nome[:i]
		}
		v := ""
		if m := reVersao.FindStringSubmatch(c.Image); m != nil {
			v = m[1]
		}
		saude := "ok"
		switch {
		case c.State != "running":
			saude = "critico"
		case strings.Contains(c.Status, "unhealthy"), strings.Contains(c.Status, "Restarting"):
			saude = "atencao"
		}
		out = append(out, Conteiner{Nome: nome, Imagem: c.Image, Versao: v, Estado: c.State, Situacao: c.Status, Saudavel: saude, CriadoEm: time.Unix(c.Created, 0), Ha: tempoNoEstado(c.Status)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	return out, true
}

var reTempoDocker = regexp.MustCompile(`(Less than a second|About a minute|About an hour|(\d+) (second|minute|hour|day|week|month|year)s?)`)

var unidadesDocker = map[string][2]string{"second": {"segundo", "segundos"}, "minute": {"minuto", "minutos"}, "hour": {"hora", "horas"},
	"day": {"dia", "dias"}, "week": {"semana", "semanas"}, "month": {"mês", "meses"}, "year": {"ano", "anos"}}

// tempoNoEstado traduz a duração do texto do Docker («Up 5 hours (healthy)», «Exited (1) 2 hours ago»). A lista de contêineres não traz a
// hora do último início; esse texto é a informação que ela dá.
func tempoNoEstado(situacao string) string {
	m := reTempoDocker.FindStringSubmatch(situacao)
	switch {
	case m == nil:
		return ""
	case m[1] == "Less than a second":
		return "há menos de 1 segundo"
	case m[1] == "About a minute":
		return "há cerca de 1 minuto"
	case m[1] == "About an hour":
		return "há cerca de 1 hora"
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return ""
	}
	return "há " + texto.Plural(n, unidadesDocker[m[3]][0], unidadesDocker[m[3]][1])
}

// ---------- Vencimentos ----------

type Vencimento struct {
	Chave    string     `json:"chave" doc:"vps, dominio, tls:<host>"`
	Titulo   string     `json:"titulo"`
	Detalhe  string     `json:"detalhe"`
	Vence    *time.Time `json:"vence_em,omitempty"`
	Dias     *int       `json:"dias,omitempty"`
	Editavel bool       `json:"editavel"`
	// semAlerta: a data aparece, mas quem avisa é «Domínio e certificados»
	semAlerta bool
}

// diasAte conta os dias inteiros que faltam até t. Passado o instante o resultado é negativo (-1 nas primeiras 24 h): vencido
// nunca aparece como «0 dias» (ROB-135).
func diasAte(t time.Time, now time.Time) int {
	if t.Before(now) {
		return -int(now.Sub(t).Hours()/24) - 1
	}
	return int(t.Sub(now).Hours() / 24)
}

func dataLocal(v string) (time.Time, bool) {
	t, ok := br.DataISOEm(v, br.Local())
	if !ok {
		return time.Time{}, false
	}
	return t.Add(23*time.Hour + 59*time.Minute), true // vence ao fim do dia
}

func (s *Service) configs(ctx context.Context, tx pgx.Tx) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT chave, valor FROM plataforma_config WHERE chave <> $1`, chaveStatus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		m[k] = v
	}
	return m, rows.Err()
}

type cacheTLS struct {
	mu sync.Mutex
	em time.Time
	v  map[string]time.Time
}

var tlsCache cacheTLS

// vencimentoTLS lê a validade do certificado que o público vê no host (cache de 1 hora). Só hosts https da configuração.
func vencimentoTLS(host string) (time.Time, bool) {
	tlsCache.mu.Lock()
	defer tlsCache.mu.Unlock()
	if tlsCache.v == nil || time.Since(tlsCache.em) > time.Hour {
		tlsCache.v, tlsCache.em = map[string]time.Time{}, time.Now()
	}
	if t, ok := tlsCache.v[host]; ok {
		return t, !t.IsZero()
	}
	t, ok := lerValidadeTLS(net.JoinHostPort(host, "443"), &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	tlsCache.v[host] = t // zero quando não leu
	return t, ok
}

// lerValidadeTLS disca conferindo o certificado e devolve a data em que ele vence (ou venceu).
func lerValidadeTLS(endereco string, cfg *tls.Config) (time.Time, bool) {
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 4 * time.Second}, "tcp", endereco, cfg)
	if err != nil {
		return validadeVencida(err, time.Now())
	}
	defer conn.Close()
	cs := conn.ConnectionState().PeerCertificates
	if len(cs) == 0 {
		return time.Time{}, false
	}
	return cs[0].NotAfter, true
}

// validadeVencida tira a data de um aperto de mão recusado porque o certificado venceu: sem ela o TLS já vencido ficaria «sem data»
// e não geraria alerta (ROB-135). Só lê a data: a conexão continua recusada.
func validadeVencida(err error, agora time.Time) (time.Time, bool) {
	var cv *tls.CertificateVerificationError
	var inv x509.CertificateInvalidError
	if !errors.As(err, &cv) || len(cv.UnverifiedCertificates) == 0 || !errors.As(cv.Err, &inv) || inv.Reason != x509.Expired {
		return time.Time{}, false
	}
	fim := cv.UnverifiedCertificates[0].NotAfter
	if inv.Cert != nil && inv.Cert.NotAfter.Before(fim) { // quem venceu foi outro certificado da cadeia
		fim = inv.Cert.NotAfter
	}
	if !fim.Before(agora) { // x509.Expired também vale para o que ainda não começou a valer
		return time.Time{}, false
	}
	return fim, true
}

func (s *Service) vencimentos(ctx context.Context, cfgs map[string]string) []Vencimento {
	now := s.Now()
	out := []Vencimento{}
	add := func(chave, titulo, detalhe string, t time.Time, ok, editavel bool) {
		v := Vencimento{Chave: chave, Titulo: titulo, Detalhe: detalhe, Editavel: editavel}
		if ok {
			d := diasAte(t, now)
			tt := t
			v.Vence, v.Dias = &tt, &d
		}
		out = append(out, v)
	}
	t, ok := dataLocal(cfgs["vps_vence_em"])
	add("vps", "VPS (hospedagem)", "data informada por você", t, ok, true)
	t, ok = dataLocal(cfgs["dominio_vence_em"])
	d := "informe a data para acompanhar"
	if ok {
		d = "data informada por você"
	}
	add("dominio", "Domínio", d, t, ok, true)
	// com a data do registro do domínio, a informada à mão deixa de valer; o alerta fica com «Domínio e certificados»
	if venc, pendente := s.registroAutomatico(); venc != nil {
		out = out[:len(out)-1]
		add("dominio", "Domínio", "data do registro do domínio", *venc, true, false)
		out[len(out)-1].semAlerta = true
	} else if pendente {
		out[len(out)-1].semAlerta = true
	}
	hosts := []string{}
	for _, raw := range []string{s.appURL, "https://" + s.cfg.Host} {
		if u, motivo := rede.ValidarURL(raw, rede.Regras{SoHTTPS: true, ExigeHost: true, SemIP: true}); motivo == rede.URLOk && !strings.Contains(u.Hostname(), "localhost") {
			hosts = append(hosts, u.Hostname())
		}
	}
	vistos := map[string]bool{}
	for _, h := range hosts {
		if vistos[h] {
			continue
		}
		vistos[h] = true
		t, ok := vencimentoTLS(h)
		add("tls:"+h, "TLS · "+h, "certificado que o público recebe", t, ok, false)
	}
	return out
}

// ---------- Versão em produção ----------

type VersaoProducao struct {
	Versao         string     `json:"versao"`
	Commit         string     `json:"commit"`
	SubiuEm        time.Time  `json:"subiu_em" doc:"Início do processo da API: o último deploy"`
	UltimaMigrat   string     `json:"ultima_migration"`
	MigratAplicada *time.Time `json:"migration_aplicada_em,omitempty"`
}

func (s *Service) versaoProducao(ctx context.Context, tx pgx.Tx) VersaoProducao {
	v := VersaoProducao{Versao: s.versao, SubiuEm: s.req.Desde()}
	if len(s.versao) >= 8 {
		v.Commit = s.versao[:8]
	} else {
		v.Commit = s.versao
	}
	var n int64
	var em time.Time
	if err := tx.QueryRow(ctx, `SELECT version_id, tstamp FROM goose_db_version WHERE is_applied ORDER BY version_id DESC LIMIT 1`).Scan(&n, &em); err == nil {
		v.UltimaMigrat = fmt.Sprintf("%04d", n)
		v.MigratAplicada = &em
		if nome := nomeMigration(n); nome != "" {
			v.UltimaMigrat = nome
		}
	}
	return v
}

func nomeMigration(n int64) string {
	ents, err := migrations.FS.ReadDir(".")
	if err != nil {
		return ""
	}
	pref := fmt.Sprintf("%04d_", n)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), pref) {
			return strings.TrimSuffix(e.Name(), ".sql")
		}
	}
	return ""
}

// ---------- Resposta da tela ----------

type PontoVPS struct {
	Em     time.Time `json:"em"`
	CPUPct float64   `json:"cpu_pct"`
	MemPct float64   `json:"mem_pct"`
	Load1  float64   `json:"load1"`
}

type VPS struct {
	Agora                 AmostraVPS     `json:"agora"`
	CPUPicoPct            float64        `json:"cpu_pico_24h_pct"`
	Serie                 []PontoVPS     `json:"serie_24h" doc:"Médias de 15 minutos"`
	Conteineres           []Conteiner    `json:"conteineres"`
	ConteineresDisponivel bool           `json:"conteineres_disponivel"`
	Vencimentos           []Vencimento   `json:"vencimentos"`
	Producao              VersaoProducao `json:"producao"`
	Alertas               []Alerta       `json:"alertas"`
}

const limiteDisco = 85.0

// Títulos que as regras de reenvio reconhecem (reenvio.go).
const (
	tituloErros5xx        = "Erros 5xx altos"
	tituloDiscoCheio      = "Disco quase cheio"
	tituloContainerParado = "Contêiner parado: "
	tituloSemBackup       = "Nenhum backup encontrado"
	tituloBackupAtrasado  = "Backup atrasado"
	tituloSemCopia        = "Backup fora da VPS não configurado"
	tituloCopiaAtrasada   = "Cópia do backup fora da VPS atrasada"
)

// PicoCPU é a maior medida de processador do período escolhido.
type PicoCPU struct {
	Pct     float64   `json:"pct"`
	Em      time.Time `json:"em"`
	PorHora bool      `json:"por_hora" doc:"Verdadeiro em 90 dias: é a maior média de 1 hora, porque as medidas de cada minuto ficam guardadas por 7 dias"`
}

// VPSDetalhada é a resposta da tela: o retrato (VPS) mais o período escolhido, a previsão e o espaço em disco. O resumo e os alertas usam só o retrato.
type VPSDetalhada struct {
	VPS
	Periodo               string           `json:"periodo" enum:"24h,7d,90d"`
	Historico             []PontoVPS       `json:"historico" doc:"Médias de 15 minutos (24h), 1 hora (7d) ou 1 dia (90d)"`
	Pico                  *PicoCPU         `json:"pico_cpu,omitempty"`
	Disco90Dias           *int             `json:"disco_90_em_dias,omitempty" doc:"Dias até o disco atingir 90%, pela tendência; ausente sem crescimento ou sem 7 dias de medidas"`
	Espaco                []EspacoServidor `json:"espaco"`
	ConteineresDeclarados bool             `json:"conteineres_configurado" doc:"Há um proxy do Docker configurado (NITROUS_CONSOLE_DOCKER_URL)"`
}

type periodoVPS struct {
	resolucao, balde, resolucaoPico string
	horas                           int
}

var periodosVPS = map[string]periodoVPS{
	"24h": {"min", "15 minutes", "min", 24},
	"7d":  {"hora", "1 hour", "min", 7 * 24},
	"90d": {"hora", "1 day", "hora", 90 * 24},
}

// inicioDaMedida: a linha de hora é datada no fim do intervalo que resume (Tick); sem isto, o gráfico e o pico ficam 1 hora adiante.
const inicioDaMedida = `(coletado_em - CASE WHEN resolucao = 'hora' THEN interval '1 hour' ELSE interval '0' END)`

// historicoVPS devolve as médias de CPU, memória e carga por balde de tempo. A origem 03:00 UTC faz o balde de 1 dia começar à meia-noite de Brasília.
func historicoVPS(ctx context.Context, tx pgx.Tx, p periodoVPS) ([]PontoVPS, error) {
	rows, err := tx.Query(ctx, `SELECT date_bin($1::text::interval, `+inicioDaMedida+`, TIMESTAMPTZ '2000-01-01 03:00:00+00') AS b, avg(cpu_pct), avg(CASE WHEN mem_total > 0 THEN mem_usada::float / mem_total * 100 END), avg(load1)
		FROM plataforma_metricas WHERE resolucao = $2 AND coletado_em >= now() - make_interval(hours => $3) AND cpu_pct IS NOT NULL GROUP BY b ORDER BY b`, p.balde, p.resolucao, p.horas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PontoVPS{}
	for rows.Next() {
		var pt PontoVPS
		var c, m, l *float64
		if err := rows.Scan(&pt.Em, &c, &m, &l); err != nil {
			return nil, err
		}
		if c != nil {
			pt.CPUPct = *c
		}
		if m != nil {
			pt.MemPct = *m
		}
		if l != nil {
			pt.Load1 = *l
		}
		out = append(out, pt)
	}
	return out, rows.Err()
}

func (s *Service) VPS(ctx context.Context, periodo string) (VPSDetalhada, error) {
	if _, err := s.Dono(ctx); err != nil {
		return VPSDetalhada{}, err
	}
	p, ok := periodosVPS[periodo]
	if !ok {
		periodo, p = "24h", periodosVPS["24h"]
	}
	base, err := s.vps(ctx)
	if err != nil {
		return VPSDetalhada{}, err
	}
	out := VPSDetalhada{VPS: base, Periodo: periodo, Historico: base.Serie, ConteineresDeclarados: s.cfg.DockerURL != ""}
	var banco int64
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if periodo != "24h" {
			if out.Historico, err = historicoVPS(ctx, tx, p); err != nil {
				return err
			}
		}
		pico := PicoCPU{PorHora: p.resolucaoPico == "hora"}
		err := tx.QueryRow(ctx, `SELECT cpu_pct, `+inicioDaMedida+` FROM plataforma_metricas
			WHERE resolucao = $1 AND coletado_em >= now() - make_interval(hours => $2) AND cpu_pct IS NOT NULL ORDER BY cpu_pct DESC, coletado_em DESC LIMIT 1`,
			p.resolucaoPico, p.horas).Scan(&pico.Pct, &pico.Em)
		switch {
		case err == nil:
			out.Pico = &pico
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if out.Disco90Dias, err = previsaoDisco(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&banco)
	})
	if err != nil {
		return VPSDetalhada{}, err
	}
	out.Espaco = s.espaco(ctx, out.Agora, banco)
	return out, nil
}

func (s *Service) vps(ctx context.Context) (VPS, error) {
	out := VPS{Serie: []PontoVPS{}, Vencimentos: []Vencimento{}, Alertas: []Alerta{}}
	out.Agora = s.col.Coletar(ctx, s.Now())
	out.Conteineres, out.ConteineresDisponivel = s.conteineres(ctx)
	var cfgs map[string]string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if cfgs, err = s.configs(ctx, tx); err != nil {
			return err
		}
		out.Producao = s.versaoProducao(ctx, tx)
		if out.Serie, err = historicoVPS(ctx, tx, periodosVPS["24h"]); err != nil {
			return err
		}
		for _, p := range out.Serie {
			out.CPUPicoPct = max(out.CPUPicoPct, p.CPUPct)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.Vencimentos = s.vencimentos(ctx, cfgs)
	out.Alertas = s.alertasVPS(out)
	return out, nil
}

func (s *Service) alertasVPS(v VPS) []Alerta {
	var a []Alerta
	if v.Agora.Disponivel {
		switch d := v.Agora.DiscoPct(); {
		case d >= 95:
			a = append(a, Alerta{Nivel: "critico", Area: "vps", Titulo: tituloDiscoCheio, Detalhe: fmt.Sprintf("%.0f%% usado: a VPS pode deixar de salvar dados.", d)})
		case d >= limiteDisco:
			a = append(a, Alerta{Nivel: "atencao", Area: "vps", Titulo: "Disco acima de 85%", Detalhe: fmt.Sprintf("%.0f%% usado.", d)})
		}
		if m := v.Agora.MemPct(); m >= 92 {
			a = append(a, Alerta{Nivel: "atencao", Area: "vps", Titulo: "Memória no limite", Detalhe: fmt.Sprintf("%.0f%% usada.", m)})
		}
	}
	for _, c := range v.Conteineres {
		if c.Saudavel == "critico" {
			a = append(a, Alerta{Nivel: "critico", Area: "vps", Titulo: tituloContainerParado + c.Nome, Detalhe: c.Situacao})
		} else if c.Saudavel == "atencao" {
			a = append(a, Alerta{Nivel: "atencao", Area: "vps", Titulo: "Contêiner com problema: " + c.Nome, Detalhe: c.Situacao})
		}
	}
	for _, e := range v.Vencimentos {
		if e.Dias == nil || e.semAlerta {
			continue
		}
		switch {
		case *e.Dias < 0:
			a = append(a, Alerta{Nivel: "critico", Area: "vps", Titulo: e.Titulo + " vencido", Detalhe: "venceu em " + br.DataBRDe(*e.Vence)})
		case *e.Dias <= 30:
			// Chave: o título antigo, para o alerta já enviado não ir de novo (ver Alerta.Chave).
			a = append(a, Alerta{Nivel: "atencao", Area: "vps", Titulo: e.Titulo + " vence em " + texto.Plural(*e.Dias, "dia", "dias"), Chave: e.Titulo + " vence em " + strconv.Itoa(*e.Dias) + " dias", Detalhe: "vence em " + br.DataBRDe(*e.Vence)})
		}
	}
	return a
}

// ---------- Vencimentos editáveis ----------

type VencimentosEntrada struct {
	VPS     string `json:"vps_vence_em" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"AAAA-MM-DD; vazio mantém"`
	Dominio string `json:"dominio_vence_em" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"AAAA-MM-DD; vazio mantém"`
	Motivo  string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) SalvarVencimentos(ctx context.Context, in VencimentosEntrada) ([]Vencimento, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := motivoObrigatorio(in.Motivo); err != nil {
		return nil, err
	}
	novos := map[string]string{}
	chaves := []string{"vps_vence_em", "dominio_vence_em"} // ordem fixa: o erro é sempre o do primeiro campo errado, e a gravação segue a mesma ordem (ROB-78)
	for i, v := range []string{in.VPS, in.Dominio} {
		if v == "" {
			continue
		}
		if _, ok := dataLocal(v); !ok {
			return nil, apperr.Invalid(map[string]string{chaves[i]: "Data inválida."})
		}
		novos[chaves[i]] = v
	}
	if len(novos) == 0 {
		return nil, apperr.Invalid(map[string]string{"vps_vence_em": "Informe ao menos uma data."})
	}
	var cfgs map[string]string
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := s.configs(ctx, tx)
		if err != nil {
			return err
		}
		for _, k := range chaves { // a mesma ordem fixa da validação (ROB-78)
			v, ok := novos[k]
			if !ok {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1,$2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, k, v); err != nil {
				return err
			}
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: "config.vencimentos", AlvoTipo: "config", AlvoNome: "vencimentos", Motivo: strings.TrimSpace(in.Motivo), Dados: map[string]any{"antes": antes, "depois": novos}}); err != nil {
			return err
		}
		cfgs, err = s.configs(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.vencimentos(ctx, cfgs), nil
}

// ---------- Coleta periódica ----------

// Iniciar liga a coleta de 1 minuto (VPS + requisições) e o resumo por hora. Devolve um canal que fecha ao encerrar.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	coleta := jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: coleta", AtrasoInicial: time.Minute, Intervalo: time.Minute, ErroJaRegistrado: true},
		func(ctx context.Context) error { return rodadaDaColeta(ctx, s.Tick, s.Avisar) })
	return juntar(ctx, coleta,
		umaVez(ctx, "console: registro da publicação", s.registrarPublicacaoInsistindo),
		jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: tamanho por empresa", AtrasoInicial: 3 * time.Minute, Intervalo: time.Hour}, s.FotografarTamanhos),
		jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: domínio", AtrasoInicial: 2 * time.Minute, Intervalo: validadeDominio}, s.VerificarDominio),
		jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: versões novas", AtrasoInicial: 5 * time.Minute, Intervalo: time.Hour}, s.ConferirVersoes))
}

// rodadaDaColeta roda a coleta e o resumo em sequência, na mesma rodada: a falha ou o pânico de um não impede o outro, e a rodada
// devolve as falhas, para o acompanhamento de tarefas não marcá-la como concluída.
func rodadaDaColeta(ctx context.Context, coletar, avisar func(context.Context) error) error {
	coleta := jobs.Rodada(ctx, "console: pânico na coleta", coletar)
	if coleta != nil {
		slog.ErrorContext(ctx, "console: coleta de métricas", "err", coleta)
	}
	resumo := jobs.Rodada(ctx, "console: pânico no resumo", avisar)
	if resumo != nil {
		slog.ErrorContext(ctx, "console: resumo e alertas", "err", resumo)
	}
	return errors.Join(coleta, resumo)
}

// Tick grava a amostra do minuto, o resumo da hora (quando a hora virou) e apaga o que passou da retenção (7 dias e 90 dias).
func (s *Service) Tick(ctx context.Context) error {
	now := s.Now().UTC().Truncate(time.Minute)
	a := s.col.Coletar(ctx, now)
	r := s.req.Fechar()
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO plataforma_metricas (resolucao, coletado_em, cpu_pct, mem_total, mem_usada, disco_total, disco_usado, load1, rede_rx_bps, rede_tx_bps, reqs, erros_5xx, p50_ms, p95_ms)
			VALUES ('min', $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			ON CONFLICT (resolucao, coletado_em) DO NOTHING`,
			now, nullF(a.Disponivel, a.CPUPct), nullI(a.Disponivel, a.MemTotal), nullI(a.Disponivel, a.MemUsada), nullI(a.Disponivel, a.DiscoTotal), nullI(a.Disponivel, a.DiscoUsado),
			nullF(a.Disponivel, a.Load1), nullI(a.Disponivel, a.RedeRxBps), nullI(a.Disponivel, a.RedeTxBps), r.Reqs, r.Erros5xx, r.P50, r.P95)
		if err != nil {
			return err
		}
		hora := now.Truncate(time.Hour)
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_metricas (resolucao, coletado_em, cpu_pct, mem_total, mem_usada, disco_total, disco_usado, load1, rede_rx_bps, rede_tx_bps, reqs, erros_5xx, p50_ms, p95_ms)
			SELECT 'hora', $1, avg(cpu_pct), max(mem_total), avg(mem_usada)::bigint, max(disco_total), max(disco_usado), avg(load1), avg(rede_rx_bps)::bigint, avg(rede_tx_bps)::bigint,
			       coalesce(sum(reqs), 0), coalesce(sum(erros_5xx), 0), avg(p50_ms)::int, max(p95_ms)
			FROM plataforma_metricas WHERE resolucao = 'min' AND coletado_em >= $2 AND coletado_em < $1
			HAVING count(*) > 0 ON CONFLICT (resolucao, coletado_em) DO NOTHING`, hora, hora.Add(-time.Hour)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_metricas WHERE resolucao = 'min' AND coletado_em < now() - interval '7 days'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_metricas WHERE resolucao = 'hora' AND coletado_em < now() - interval '90 days'`); err != nil {
			return err
		}
		return s.registrarDisponibilidade(ctx, tx, now)
	})
}

func nullF(ok bool, v float64) any {
	if !ok {
		return nil
	}
	return v
}
func nullI(ok bool, v int64) any {
	if !ok {
		return nil
	}
	return v
}
