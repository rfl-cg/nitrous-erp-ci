package stone

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/rede"
	"regexp"
	"strings"
	"time"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/br"
)

// API de conciliação da Stone para o lojista (CON-01). A chave é criada pelo titular da conta no Portal Stone (Perfil › Chaves de
// Autenticação › Criar chave › «API de Conciliação Stone»), vale para todos os StoneCodes do documento e entra por HTTP Basic (a chave
// como usuário, senha vazia) com o cabeçalho «x-user-type: client». Cada dia é um arquivo XML, pedido só depois das 5h do dia seguinte.
// https://conciliacao.stone.com.br/reference/overview-da-api-cliente-stone
// https://conciliacao.stone.com.br/reference/extrato-da-agenda-stone

const (
	apiPadrao = "https://conciliation.stone.com.br"
	maxResp   = 64 << 20
	// LayoutPadrao é o layout pedido (o parser entende 2.2, 2.4 e 2.5).
	LayoutPadrao = "XML2_4"
)

var reCodigo = regexp.MustCompile(`^[0-9]{3,20}$`)

// Config do conector. APIURL só vale fora de produção (servidor falso dos testes).
type Config struct {
	APIURL   string
	Producao bool
	HTTP     *http.Client
}

func (c Config) api() string { return rede.URLDeAPI(c.Producao, c.APIURL, apiPadrao) }

// Conector implementa integracoes.Conector e entrega os arquivos de cada dia.
type Conector struct {
	cfg  Config
	http *http.Client
}

var _ integracoes.Conector = (*Conector)(nil)

func Novo(cfg Config) *Conector {
	h := cfg.HTTP
	if h == nil {
		h = &http.Client{Timeout: 2*time.Minute + 10*time.Second, CheckRedirect: rede.SeguirSemCredenciais()} // a Stone tem 2 min de limite por pedido; ela entrega o arquivo por um 307 para o armazenamento, que é seguido sem o Authorization (SEG-31)
	}
	return &Conector{cfg: cfg, http: h}
}

func (c *Conector) ID() string { return ID }

func (c *Conector) Campos() []integracoes.Campo {
	return []integracoes.Campo{
		{Nome: "chave_api", Rotulo: "Chave da API de Conciliação", Secreto: true, Obrigatorio: true,
			Ajuda: "No Portal Stone: Perfil › Chaves de Autenticação › Criar chave › API de Conciliação Stone. Só o titular da conta vê esse menu."},
		{Nome: "codigo_afiliacao", Rotulo: "StoneCode (código de afiliação)", Obrigatorio: true,
			Ajuda: "O código numérico do estabelecimento, no Portal Stone ou na fatura. A chave vale para todos os StoneCodes do mesmo CNPJ."},
	}
}

func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}

// ErroAPI é uma resposta de erro da Stone (a mensagem vai à tela: português, sem a chave).
type ErroAPI struct{ Status int }

func (e *ErroAPI) Error() string {
	switch e.Status {
	case 400:
		return "a Stone recusou o pedido (confira o StoneCode e a data)"
	case 401:
		return "a Stone não aceitou a chave (confira a chave e se ela não foi excluída no Portal)"
	case 403:
		return "esta chave não é do StoneCode informado"
	case 404:
		return "a Stone não encontrou o pedido (confira o StoneCode: só números)"
	case 503:
		return "o sistema de conciliação da Stone está indisponível; tente novamente depois das 5h (horário de Brasília)"
	case 504:
		return "a Stone não respondeu no prazo; tente novamente"
	}
	return fmt.Sprintf("a Stone respondeu com erro (%d)", e.Status)
}

// Temporario diz se vale tentar de novo mais tarde (a chave e o código estão certos).
func (e *ErroAPI) Temporario() bool { return e.Status == 429 || e.Status >= 500 }

func autorizacao(chave string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(chave+":"))
}

// Baixar pede o arquivo de conciliação do dia (a Stone entrega compactado; o parser aceita os dois jeitos).
func (c *Conector) Baixar(ctx context.Context, cred integracoes.Credenciais, dia time.Time) ([]byte, error) {
	chave, codigo := strings.TrimSpace(cred["chave_api"]), strings.TrimSpace(cred["codigo_afiliacao"])
	if chave == "" || !reCodigo.MatchString(codigo) {
		return nil, errors.New("informe a chave da API e o StoneCode (só números)")
	}
	u := c.cfg.api() + "/v2/merchant/" + url.PathEscape(codigo) + "/conciliation-file/" + dia.Format("20060102") + "?layout=" + LayoutPadrao
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", autorizacao(chave))
	req.Header.Set("x-user-type", "client")
	req.Header.Set("Accept", "application/xml")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("não foi possível comunicar com a Stone; tente novamente")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		return nil, &ErroAPI{Status: res.StatusCode}
	}
	b, err := rede.LerCorpo(res.Body, maxResp)
	if errors.Is(err, rede.ErrCorpoGrande) {
		return nil, errors.New("o arquivo da Stone é grande demais")
	}
	if err != nil {
		return nil, errors.New("a resposta da Stone foi interrompida; tente novamente")
	}
	return b, nil
}

// Testar confere a chave e o StoneCode pedindo o arquivo de anteontem (sempre já gerado).
func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Teste, error) {
	b, err := c.Baixar(ctx, cred, time.Now().In(br.Local()).AddDate(0, 0, -2))
	if err != nil {
		return integracoes.Teste{}, err
	}
	if _, err := (Adaptador{}).Ler("teste", b); err != nil {
		return integracoes.Teste{}, errors.New("a Stone respondeu, mas não com um arquivo de conciliação")
	}
	codigo := strings.TrimSpace(cred["codigo_afiliacao"])
	return integracoes.Teste{ExtContaID: codigo, Apelido: "Stone " + codigo, Escopos: []string{"conciliacao"}}, nil
}

// Arquivo baixa e já interpreta o arquivo do dia.
func (c *Conector) Arquivo(ctx context.Context, cred integracoes.Credenciais, dia time.Time) (*adquirentes.Arquivo, []byte, error) {
	b, err := c.Baixar(ctx, cred, dia)
	if err != nil {
		return nil, nil, err
	}
	a, err := (Adaptador{}).Ler(dia.Format("20060102"), b)
	return a, b, err
}
