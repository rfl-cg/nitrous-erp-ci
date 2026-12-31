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
	prevRx    uint64
	prevTx    uint64
	prevNetAt time.Time
}

// AmostraVPS é uma leitura da VPS.
type AmostraVPS struct {
	Disponivel bool      `json:"disponivel" doc:"Falso quando o /proc do host não está montado (dev, testes)"`
	ColetadoEm time.Time `json:"coletado_em"`
	CPUPct     float64   `json:"cpu_pct"`
	Nucleos    int       `json:"nucleos"`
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

func lerCPU(dir string) (total, ocioso uint64, nucleos int, err error) {
	f, err := os.Open(filepath.Join(dir, "stat"))
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		campos := strings.Fields(sc.Text())
		if len(campos) < 5 || !strings.HasPrefix(campos[0], "cpu") {
			continue
		}
		if campos[0] != "cpu" {
			nucleos++
			continue
		}
		for i, c := range campos[1:] {
			if i >= 8 {
				break
			}
			n, _ := strconv.ParseUint(c, 10, 64)
			total += n
			if i == 3 || i == 4 { // idle + iowait
				ocioso += n
			}
		}
	}
	if total == 0 {
		return 0, 0, 0, errors.New("stat sem a linha cpu")
	}
	return total, ocioso, nucleos, nil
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
	a := AmostraVPS{ColetadoEm: now}
	dir := c.cfg.ProcDir
	if dir == "" {
		return a
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	total, ocioso, nuc, err := lerCPU(dir)
	if err != nil {
		slog.Warn("console: leitura do /proc do host", "err", err)
		return a
	}
	if !c.prevCPUOk {
		// sem leitura anterior: espera um instante para ter um intervalo
		c.mu.Unlock()
		esperouErr := espera.Dormir(ctx, 250*time.Millisecond) // cancelamento (desligamento) pula a segunda leitura
		c.mu.Lock()
		t2, o2, _, err := lerCPU(dir)
		if esperouErr == nil && err == nil {
			c.prevCPU, c.prevCPUOk = [2]uint64{total, ocioso}, true
			total, ocioso = t2, o2
		}
	}
	if c.prevCPUOk && total > c.prevCPU[0] {
		dt, di := float64(total-c.prevCPU[0]), float64(ocioso-c.prevCPU[1])
		a.CPUPct = (1 - di/dt) * 100
		if a.CPUPct < 0 {
			a.CPUPct = 0
		}
	}
	c.prevCPU, c.prevCPUOk = [2]uint64{total, ocioso}, true
	a.Nucleos = nuc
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
		slog.Warn("console: docker-socket-proxy", "err", err)
		return []Conteiner{}, false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		slog.Warn("console: docker-socket-proxy", "status", res.StatusCode)
		return []Conteiner{}, false
	}
	var cs []dockerCont
	if err := rede.LerJSON(res.Body, 4<<20, &cs); err != nil {
		if errors.Is(err, rede.ErrCorpoGrande) {
			slog.Warn("console: docker-socket-proxy mandou resposta grande demais", "err", err)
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
		out = append(out, Conteiner{Nome: nome, Imagem: c.Image, Versao: v, Estado: c.State, Situacao: c.Status, Saudavel: saude, CriadoEm: time.Unix(c.Created, 0)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	return out, true
}

// ---------- Vencimentos ----------

type Vencimento struct {
	Chave    string     `json:"chave" doc:"vps, dominio, tls:<host>"`
	Titulo   string     `json:"titulo"`
	Detalhe  string     `json:"detalhe"`
	Vence    *time.Time `json:"vence_em,omitempty"`
	Dias     *int       `json:"dias,omitempty"`
	Editavel bool       `json:"editavel"`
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

func (s *Service) VPS(ctx context.Context) (VPS, error) {
	if _, err := s.Dono(ctx); err != nil {
		return VPS{}, err
	}
	return s.vps(ctx)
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
		rows, err := tx.Query(ctx, `SELECT date_bin('15 minutes', coletado_em, TIMESTAMPTZ '2000-01-01') AS b, avg(cpu_pct), avg(CASE WHEN mem_total > 0 THEN mem_usada::float / mem_total * 100 END), avg(load1)
			FROM plataforma_metricas WHERE resolucao = 'min' AND coletado_em >= now() - interval '24 hours' AND cpu_pct IS NOT NULL GROUP BY b ORDER BY b`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PontoVPS
			var m, l *float64
			var c *float64
			if err := rows.Scan(&p.Em, &c, &m, &l); err != nil {
				return err
			}
			if c != nil {
				p.CPUPct = *c
			}
			if m != nil {
				p.MemPct = *m
			}
			if l != nil {
				p.Load1 = *l
			}
			if p.CPUPct > out.CPUPicoPct {
				out.CPUPicoPct = p.CPUPct
			}
			out.Serie = append(out.Serie, p)
		}
		return rows.Err()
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
		if e.Dias == nil {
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
		func(ctx context.Context) error {
			// A coleta e o resumo seguem em sequência na mesma rodada; o pânico de um não impede o outro.
			if err := jobs.Rodada(ctx, "console: pânico na coleta", s.Tick); err != nil {
				slog.Error("console: coleta de métricas", "err", err)
			}
			if err := jobs.Rodada(ctx, "console: pânico no resumo", s.Avisar); err != nil {
				slog.Error("console: resumo e alertas", "err", err)
			}
			return nil
		})
	return juntar(ctx, coleta,
		umaVez(ctx, "console: registro da publicação", s.registrarPublicacao),
		jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: versões novas", AtrasoInicial: 5 * time.Minute, Intervalo: 24 * time.Hour}, s.conferirVersoes))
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
		_, err = tx.Exec(ctx, `DELETE FROM plataforma_metricas WHERE resolucao = 'hora' AND coletado_em < now() - interval '90 days'`)
		return err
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
