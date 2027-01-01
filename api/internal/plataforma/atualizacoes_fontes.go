package plataforma

// Consultas aos registros públicos (CD-24) e a comparação de versões. De cada componente só saem o nome e a versão.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"nitrous/api/internal/platform/rede"
)

const (
	maxRespostaVersoes = 4 << 20
	prazoFonte         = 15 * time.Second
	falhasSeguidas     = 3 // depois disso a fonte fica de fora até a próxima conferência
	maxEsperaFonte     = 48 * time.Hour
)

var (
	errFonteFora        = errors.New("fonte de versões sem resposta")
	errNaoPublicado     = errors.New("componente não encontrado no registro")
	clienteDasVersoes   = rede.ClienteHostFixo(prazoFonte)
	paginasPorConsulta  = 3
	consultasPorLoteOSV = 500
)

// ---------- Fontes ----------

// fonteRemota conta o que aconteceu com um registro numa conferência: a espera pedida por ele e as falhas seguidas.
type fonteRemota struct {
	mu       sync.Mutex
	agora    func() time.Time
	espera   time.Time // não consultar antes disto (Retry-After)
	seguidas int
	falhou   bool
	usada    bool
}

func (f *fonteRemota) liberada() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usada = true
	if f.seguidas >= falhasSeguidas || f.agora().Before(f.espera) {
		f.falhou = true
		return false
	}
	return true
}

func (f *fonteRemota) registrar(falha bool, espera time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !falha {
		f.seguidas = 0
		return
	}
	f.falhou = true
	f.seguidas++
	if espera > 0 {
		if ate := f.agora().Add(min(espera, maxEsperaFonte)); ate.After(f.espera) {
			f.espera = ate
		}
	}
}

// esperaPedida é quanto o registro pediu para esperar; 429 sem o cabeçalho espera uma hora.
func esperaPedida(res *http.Response, agora time.Time) time.Duration {
	if d, ok := rede.EsperaDoRetryAfter(res.Header.Get("Retry-After"), agora); ok {
		return min(d, maxEsperaFonte)
	}
	if res.StatusCode == http.StatusTooManyRequests {
		return time.Hour
	}
	return 0
}

// pedir faz uma chamada a um registro: GET, ou POST quando há corpo.
func (f *fonteRemota) pedir(ctx context.Context, endereco string, corpo, saida any) error {
	if !f.liberada() {
		return errFonteFora
	}
	metodo, entrada := http.MethodGet, io.Reader(nil)
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		metodo, entrada = http.MethodPost, bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, endereco, entrada)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "console-versoes")
	req.Header.Set("Accept", "application/json")
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := clienteDasVersoes.Do(req)
	if err != nil {
		f.registrar(true, 0)
		return errFonteFora
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		f.registrar(false, 0)
		return errNaoPublicado
	case res.StatusCode != http.StatusOK:
		f.registrar(true, esperaPedida(res, f.agora()))
		return errFonteFora
	}
	if err := rede.LerJSON(res.Body, maxRespostaVersoes, saida); err != nil {
		f.registrar(true, 0)
		return errFonteFora
	}
	f.registrar(false, 0)
	return nil
}

// caminhoDoModulo aplica a codificação do proxy de módulos: maiúscula vira «!» e a minúscula.
func caminhoDoModulo(nome string) string {
	var b strings.Builder
	for _, r := range nome {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return escaparCaminho(b.String())
}

func escaparCaminho(nome string) string {
	partes := strings.Split(nome, "/")
	for i, p := range partes {
		partes[i] = strings.ReplaceAll(url.PathEscape(p), "%21", "!") // o «!» do proxy de módulos vai como está
	}
	return strings.Join(partes, "/")
}

func ultimaDoModulo(ctx context.Context, f *fonteRemota, base, nome string) (string, error) {
	var r struct {
		Version string `json:"Version"`
	}
	err := f.pedir(ctx, strings.TrimRight(base, "/")+"/"+caminhoDoModulo(nome)+"/@latest", nil, &r)
	return r.Version, err
}

func ultimaDoNPM(ctx context.Context, f *fonteRemota, base, nome string) (string, error) {
	var r struct {
		Version string `json:"version"`
	}
	err := f.pedir(ctx, strings.TrimRight(base, "/")+"/"+escaparCaminho(nome)+"/latest", nil, &r)
	return r.Version, err
}

// ultimaDoGo devolve a correção mais nova da linha em uso; sem ela, a versão estável mais nova.
func ultimaDoGo(ctx context.Context, f *fonteRemota, endereco, atual string) (string, error) {
	var lista []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := f.pedir(ctx, endereco, nil, &lista); err != nil {
		return "", err
	}
	em, _ := lerNumeroDeVersao(atual)
	linha, geral := "", ""
	for _, v := range lista {
		n, ok := lerNumeroDeVersao(v.Version)
		if !v.Stable || !ok {
			continue
		}
		s := strings.TrimPrefix(v.Version, "go")
		if n.partes[0] == em.partes[0] && n.partes[1] == em.partes[1] && maisNova(s, linha) {
			linha = s
		}
		if maisNova(s, geral) {
			geral = s
		}
	}
	if maisNova(linha, atual) {
		return linha, nil
	}
	return geral, nil
}

// ultimaDoPostgres devolve a correção mais nova da versão principal em uso; sem ela, a principal corrente.
func ultimaDoPostgres(ctx context.Context, f *fonteRemota, endereco, atual string) (string, error) {
	var lista []struct {
		Major       string `json:"major"`
		LatestMinor string `json:"latestMinor"`
		Current     bool   `json:"current"`
	}
	if err := f.pedir(ctx, endereco, nil, &lista); err != nil {
		return "", err
	}
	principal, _, _ := strings.Cut(atual, ".")
	linha, corrente := "", ""
	for _, v := range lista {
		if v.Major == principal {
			linha = v.Major + "." + v.LatestMinor
		}
		if v.Current {
			corrente = v.Major + "." + v.LatestMinor
		}
	}
	if maisNova(linha, atual) || corrente == "" {
		return linha, nil
	}
	return corrente, nil
}

// ---------- Falhas conhecidas (OSV) ----------

type pacoteVersao struct{ ecossistema, nome, versao string }

type falhaConhecida struct {
	ids       []string
	gravidade string
}

// ecossistemaOSV são os nomes da base; o PostgreSQL não tem falhas por versão lá.
var ecossistemaOSV = map[string]string{"go": "Go", "npm": "npm"}

// falhasDosPacotes consulta a base em lotes e devolve os identificadores por pacote.
func falhasDosPacotes(ctx context.Context, f *fonteRemota, base string, pacotes []pacoteVersao) (map[pacoteVersao][]string, error) {
	type consulta struct {
		Package struct {
			Ecosystem string `json:"ecosystem"`
			Name      string `json:"name"`
		} `json:"package"`
		Version   string `json:"version"`
		PageToken string `json:"page_token,omitempty"`
		de        pacoteVersao
	}
	var fila []consulta
	for _, p := range pacotes {
		c := consulta{Version: strings.TrimSuffix(strings.TrimPrefix(p.versao, "v"), "+incompatible"), de: p}
		c.Package.Ecosystem, c.Package.Name = ecossistemaOSV[p.ecossistema], p.nome
		fila = append(fila, c)
	}
	out := map[pacoteVersao][]string{}
	for pagina := 0; len(fila) > 0 && pagina < paginasPorConsulta; pagina++ {
		var proximas []consulta
		for lote := range slices.Chunk(fila, consultasPorLoteOSV) {
			var r struct {
				Results []struct {
					Vulns []struct {
						ID string `json:"id"`
					} `json:"vulns"`
					NextPageToken string `json:"next_page_token"`
				} `json:"results"`
			}
			if err := f.pedir(ctx, strings.TrimRight(base, "/")+"/v1/querybatch", map[string]any{"queries": lote}, &r); err != nil {
				return nil, err
			}
			if len(r.Results) != len(lote) {
				f.registrar(true, 0)
				return nil, errFonteFora
			}
			for i, res := range r.Results {
				for _, v := range res.Vulns {
					out[lote[i].de] = append(out[lote[i].de], v.ID)
				}
				if res.NextPageToken != "" {
					c := lote[i]
					c.PageToken = res.NextPageToken
					proximas = append(proximas, c)
				}
			}
		}
		fila = proximas
	}
	return out, nil
}

type detalheDeFalha struct {
	ID               string   `json:"id"`
	Aliases          []string `json:"aliases"`
	Withdrawn        string   `json:"withdrawn"`
	DatabaseSpecific struct {
		Severity string `json:"severity"`
	} `json:"database_specific"`
}

var gravidadeOSV = map[string]string{"LOW": "baixa", "MODERATE": "moderada", "MEDIUM": "moderada", "HIGH": "alta", "CRITICAL": "critica"}

// agruparFalhas junta os identificadores que são a mesma falha (um é apelido do outro), sem as retiradas, com a pior gravidade.
// Falha sem detalhe entra com a gravidade vazia.
func agruparFalhas(ids []string, detalhes map[string]detalheDeFalha) falhaConhecida {
	var out falhaConhecida
	visto := map[string]bool{}
	ids = slices.Clone(ids)
	// o GHSA é o que traz a gravidade: vem primeiro e representa o grupo
	slices.SortFunc(ids, func(a, b string) int {
		ga, gb := strings.HasPrefix(a, "GHSA-"), strings.HasPrefix(b, "GHSA-")
		if ga != gb {
			if ga {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	for _, id := range ids {
		d := detalhes[id]
		if d.Withdrawn != "" {
			continue
		}
		g := gravidadeOSV[strings.ToUpper(d.DatabaseSpecific.Severity)]
		if ordemDeGravidade[g] > ordemDeGravidade[out.gravidade] {
			out.gravidade = g
		}
		repetida := visto[id] || slices.ContainsFunc(d.Aliases, func(a string) bool { return visto[a] })
		visto[id] = true
		for _, a := range d.Aliases {
			visto[a] = true
		}
		if !repetida {
			out.ids = append(out.ids, id)
		}
	}
	slices.Sort(out.ids)
	return out
}

// ---------- Versões ----------

type numeroDeVersao struct {
	partes [3]int
	previa string // «rc.1», data de pseudoversão…
}

// lerNumeroDeVersao aceita «v1.2.3», «go1.27.5», «18.1», prévias e metadados de build.
func lerNumeroDeVersao(v string) (n numeroDeVersao, ok bool) {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "go"), "v")
	v, _, _ = strings.Cut(v, "+")
	v, n.previa, _ = strings.Cut(v, "-")
	// «1.28rc1» (Go) e «19beta1» (PostgreSQL) são prévias sem traço
	if i := strings.IndexFunc(v, func(r rune) bool { return r != '.' && !unicode.IsDigit(r) }); i >= 0 {
		v, n.previa = v[:i], v[i:]+n.previa
	}
	partes := strings.Split(v, ".")
	if len(partes) > 3 {
		return n, false
	}
	for i, p := range partes {
		x, err := strconv.Atoi(p)
		if err != nil {
			return n, false
		}
		n.partes[i] = x
	}
	return n, true
}

// maisNova diz se a candidata é uma versão estável posterior à atual. Prévia nunca é oferecida. Atual vazia aceita qualquer estável.
func maisNova(candidata, atual string) bool {
	c, ok := lerNumeroDeVersao(candidata)
	if !ok || c.previa != "" {
		return false
	}
	if atual == "" {
		return true
	}
	a, ok := lerNumeroDeVersao(atual)
	if !ok {
		return false
	}
	if d := slices.Compare(c.partes[:], a.partes[:]); d != 0 {
		return d > 0
	}
	return a.previa != ""
}

// riscoDaTroca: correção = baixo, versão secundária = médio, versão principal = alto. No PostgreSQL o segundo número já é a correção.
func riscoDaTroca(eco, atual, nova string) (risco, motivo string) {
	a, _ := lerNumeroDeVersao(atual)
	n, _ := lerNumeroDeVersao(nova)
	switch {
	case a.partes[0] != n.partes[0]:
		return "alto", "maior"
	case eco != "postgres" && a.partes[1] != n.partes[1]:
		return "medio", "recursos"
	}
	return "baixo", "correcoes"
}
