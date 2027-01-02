package iam

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// SAAS-04: escolha do plano no cadastro. Desligada (padrão), o cadastro ignora tudo o que estiver aqui.

const (
	cicloMensal = "mensal"
	cicloAnual  = "anual"

	catalogoCadastroTTL = time.Minute
	repeticaoCadastro   = 48 * time.Hour

	msgPlanoIndisponivel = "Este plano não está mais disponível. Selecione outro."
)

// PlanoDoCadastro é um plano oferecido no cadastro público. Valor ausente: preço não definido; limite ausente: sem limite.
type PlanoDoCadastro struct {
	Codigo          string   `json:"codigo"`
	Nome            string   `json:"nome"`
	Descricao       string   `json:"descricao"`
	PrecoMensal     *string  `json:"preco_mensal,omitempty" doc:"Reais por mês, em texto decimal"`
	PrecoAnual      *string  `json:"preco_anual,omitempty" doc:"Reais por ano"`
	MaxUsuarios     *int     `json:"max_usuarios,omitempty"`
	MaxLojas        *int     `json:"max_lojas,omitempty"`
	MaxNotasMes     *int     `json:"max_notas_mes,omitempty"`
	MaxMensagensMes *int     `json:"max_mensagens_mes,omitempty"`
	Servicos        []string `json:"servicos" doc:"Códigos dos serviços incluídos"`
	Destaque        bool     `json:"destaque" doc:"Plano indicado"`
}

// ServicoDoCadastro é um serviço que pode ser contratado à parte. O preço é sempre mensal.
type ServicoDoCadastro struct {
	Codigo      string   `json:"codigo"`
	Nome        string   `json:"nome"`
	Descricao   string   `json:"descricao"`
	PrecoMensal *string  `json:"preco_mensal,omitempty"`
	Depende     []string `json:"depende" doc:"Serviços incluídos junto"`
}

// CatalogoDoCadastro é o que a tela de cadastro mostra na etapa do plano.
type CatalogoDoCadastro struct {
	Planos    []PlanoDoCadastro   `json:"planos"`
	Servicos  []ServicoDoCadastro `json:"servicos"`
	TesteDias int                 `json:"teste_dias"`
}

// AssinaturaEscolhida é o pedido registrado, com os preços do servidor no momento do cadastro. Não é cobrança.
type AssinaturaEscolhida struct {
	Plano         string   `json:"plano"`
	PlanoNome     string   `json:"plano_nome"`
	Ciclo         string   `json:"ciclo" enum:"mensal,anual"`
	Servicos      []string `json:"servicos" doc:"Serviços contratados à parte, com as dependências"`
	ValorPlano    *string  `json:"valor_plano,omitempty" doc:"Por mês ou por ano, conforme o ciclo; ausente: preço não definido"`
	ValorServicos *string  `json:"valor_servicos,omitempty" doc:"Soma por mês dos serviços à parte; ausente: preço não definido"`
	Total         *string  `json:"total,omitempty" doc:"Total por mês; só no ciclo mensal com todos os preços definidos"`
}

type catalogoEmMemoria struct {
	sync.Mutex
	ate   time.Time
	valor CatalogoDoCadastro
}

// cadastroPublicoAberto é o teto do ambiente (CadastroAberto) e, dentro dele, a chave do dono no console (CD-40).
func (s *Service) cadastroPublicoAberto(ctx context.Context) (aberto bool, err error) {
	if !s.CadastroAberto {
		return false, nil
	}
	err = s.db.AppTx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, `SELECT app_cadastro_publico()`).Scan(&aberto) })
	return aberto, err
}

// escolhaDePlano diz se o dono ligou a escolha do plano no cadastro (desligada por padrão).
func (s *Service) escolhaDePlano(ctx context.Context) (ligada bool, err error) {
	err = s.db.AppTx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, `SELECT app_cadastro_planos()`).Scan(&ligada) })
	return ligada, err
}

func lerCatalogoDoCadastro(ctx context.Context, tx pgx.Tx) (c CatalogoDoCadastro, err error) {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT app_cadastro_catalogo()`).Scan(&raw); err != nil {
		return c, err
	}
	return c, json.Unmarshal(raw, &c)
}

// CatalogoPublico devolve o catálogo do cadastro, guardado por um minuto. Com o cadastro fechado ou a escolha desligada, 404.
func (s *Service) CatalogoPublico(ctx context.Context) (CatalogoDoCadastro, error) {
	ligada := false
	aberto, err := s.cadastroPublicoAberto(ctx)
	if err != nil {
		return CatalogoDoCadastro{}, err
	}
	if aberto {
		if ligada, err = s.escolhaDePlano(ctx); err != nil {
			return CatalogoDoCadastro{}, err
		}
	}
	if !ligada {
		return CatalogoDoCadastro{}, apperr.NotFound("A escolha de plano não está disponível neste servidor.")
	}
	m := &s.catalogoCadastro
	m.Lock()
	defer m.Unlock()
	if agora := s.Now(); agora.Before(m.ate) {
		return m.valor, nil
	}
	var c CatalogoDoCadastro
	err = s.db.AppTx(ctx, func(tx pgx.Tx) (err error) {
		c, err = lerCatalogoDoCadastro(ctx, tx)
		return err
	})
	if err == nil {
		m.valor, m.ate = c, s.Now().Add(catalogoCadastroTTL)
	}
	return c, err
}

// semEscolha zera o que o cadastro só aceita com a escolha de plano ligada.
func (in *CadastroInput) semEscolha() {
	in.Plano, in.Ciclo, in.Servicos, in.CodigoCupom, in.chaveRepeticao = "", "", nil, "", ""
}

// resumoDoEnvio identifica o que foi enviado, sem a senha e sem o desafio: o reenvio com outro conteúdo não devolve a conta.
func resumoDoEnvio(in CadastroInput) string {
	servicos := slices.Sorted(slices.Values(in.Servicos))
	ciclo := strings.TrimSpace(in.Ciclo)
	if ciclo == "" {
		ciclo = cicloMensal
	}
	partes := []string{in.Empresa, in.Loja, br.DocCNPJ(in.CNPJ), in.Nome, in.Plano, ciclo, strings.Join(slices.Compact(servicos), ","), strings.ToUpper(in.CodigoCupom)}
	for i := range partes {
		partes[i] = strings.TrimSpace(partes[i])
	}
	raw, _ := json.Marshal(partes)
	return token.HashHex(string(raw))
}

// conferirRepeticao recusa o tamanho errado da Idempotency-Key (só com a escolha de plano ligada).
func conferirRepeticao(chave string) error {
	if n := utf8.RuneCountInString(chave); n != 0 && (n < 16 || n > 64) {
		return apperr.Invalid(map[string]string{"idempotency_key": "Informe uma chave de 16 a 64 caracteres."})
	}
	return nil
}

// conferirEscolha valida o que não depende do banco. Sem plano, o cadastro é o de sempre.
func conferirEscolha(f apperr.Fields, in *CadastroInput) {
	in.Plano, in.Ciclo, in.CodigoCupom = strings.TrimSpace(in.Plano), strings.TrimSpace(in.Ciclo), strings.TrimSpace(in.CodigoCupom)
	f.SemControle("cupom", in.CodigoCupom)
	if in.Plano == "" {
		if in.CodigoCupom != "" || len(in.Servicos) > 0 {
			f.Add("plano", "Selecione um plano.")
		}
		return
	}
	if in.Ciclo == "" {
		in.Ciclo = cicloMensal
	}
	if in.Ciclo != cicloMensal && in.Ciclo != cicloAnual {
		f.Add("ciclo", "Selecione mensal ou anual.")
	}
}

// montarEscolha confere, na transação que cria a empresa, o plano e os serviços pedidos contra o catálogo, acrescenta as
// dependências, retira o que o plano já inclui e calcula os valores com os preços do servidor. A trava compartilhada do catálogo
// segura o plano até a gravação.
func montarEscolha(ctx context.Context, tx pgx.Tx, in CadastroInput) (*AssinaturaEscolhida, error) {
	indisponivel := apperr.Invalid(map[string]string{"plano": msgPlanoIndisponivel})
	if err := planos.TravarPlanoDisponivel(ctx, tx, in.Plano); err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindInvalid {
			return nil, indisponivel
		}
		return nil, err
	}
	c, err := lerCatalogoDoCadastro(ctx, tx)
	if err != nil {
		return nil, err
	}
	a, ok := cotar(c, in.Plano, in.Ciclo, in.Servicos)
	if a == nil {
		return nil, indisponivel
	}
	if !ok {
		return nil, apperr.Invalid(map[string]string{"servicos": "Um dos serviços escolhidos não está mais disponível. Revise a seleção."})
	}
	return a, nil
}

// cotar calcula o pedido. Devolve nil sem o plano no catálogo e ok=false com um serviço desconhecido.
func cotar(c CatalogoDoCadastro, plano, ciclo string, pedidos []string) (*AssinaturaEscolhida, bool) {
	i := slices.IndexFunc(c.Planos, func(p PlanoDoCadastro) bool { return p.Codigo == plano })
	if i < 0 {
		return nil, false
	}
	p := c.Planos[i]
	servico := map[string]ServicoDoCadastro{}
	for _, s := range c.Servicos {
		servico[s.Codigo] = s
	}
	escolhidos := map[string]bool{}
	fila := slices.Clone(pedidos)
	for _, cod := range pedidos {
		if _, existe := servico[cod]; !existe {
			return &AssinaturaEscolhida{}, false
		}
	}
	for len(fila) > 0 {
		cod := fila[0]
		fila = fila[1:]
		if s, existe := servico[cod]; existe && !escolhidos[cod] {
			escolhidos[cod] = true
			fila = append(fila, s.Depende...)
		}
	}
	a := &AssinaturaEscolhida{Plano: p.Codigo, PlanoNome: p.Nome, Ciclo: ciclo, Servicos: []string{}}
	soma, definida := decimal.Zero, true
	for _, s := range c.Servicos { // na ordem do catálogo
		if !escolhidos[s.Codigo] || slices.Contains(p.Servicos, s.Codigo) {
			continue
		}
		a.Servicos = append(a.Servicos, s.Codigo)
		if s.PrecoMensal == nil {
			definida = false
			continue
		}
		soma = soma.Add(num.TextoOuZero(*s.PrecoMensal).Round(2))
	}
	if definida {
		a.ValorServicos = num.Ptr(num.S2(soma))
	}
	preco := p.PrecoMensal
	if ciclo == cicloAnual {
		preco = p.PrecoAnual
	}
	if preco != nil {
		v := num.TextoOuZero(*preco).Round(2)
		a.ValorPlano = num.Ptr(num.S2(v))
	}
	a.somarTotal()
	return a, true
}

// registrarEscolha resgata o cupom e grava o pedido, na transação do cadastro e já dentro da empresa nova.
func (s *Service) registrarEscolha(ctx context.Context, tx pgx.Tx, in CadastroInput, cnpj string, a *AssinaturaEscolhida) error {
	b, err := s.Cupons().Resgatar(ctx, tx, in.CodigoCupom, a.Plano, a.Ciclo, cnpj)
	if err != nil {
		return err
	}
	var cupom *uuid.UUID
	if b.ID != uuid.Nil {
		cupom = &b.ID
	}
	_, err = tx.Exec(ctx, `SELECT app_assinatura_pedir($1,$2,$3,$4::text::numeric,$5::text::numeric,$6,$7)`,
		a.Plano, a.Ciclo, a.Servicos, a.ValorPlano, a.ValorServicos, cupom, s.Now())
	return err
}

// guardarRepeticao registra, na transação do cadastro, o resumo da Idempotency-Key.
func (s *Service) guardarRepeticao(ctx context.Context, tx pgx.Tx, chave, corpo string, uid uuid.UUID) error {
	if chave == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT app_cadastro_repeticao($1,$2,$3,$4)`, token.HashHex(chave), corpo, uid, s.Now())
	return err
}

// descartarSessao encerra a sessão aberta pelo Login quando a resposta do reenvio é uma recusa.
func (s *Service) descartarSessao(ctx context.Context, tk Tokens) {
	if tk.RefreshToken == "" {
		return
	}
	if err := s.Logout(ctx, tk.RefreshToken); err != nil {
		slog.ErrorContext(ctx, "cadastro: encerrar a sessão do reenvio recusado", "err", err)
	}
}

// escolhaRegistrada é o pedido gravado no cadastro da empresa, para o reenvio responder como o primeiro envio. Sem pedido: nil.
func escolhaRegistrada(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) (*AssinaturaEscolhida, error) {
	a := &AssinaturaEscolhida{}
	err := tx.QueryRow(ctx, `SELECT a.plano, coalesce(p.nome, a.plano), a.ciclo, a.servicos, round(a.preco_plano, 2)::text, round(a.preco_servicos, 2)::text
		FROM plataforma_assinatura_pedidos a LEFT JOIN plataforma_planos p ON p.codigo = a.plano WHERE a.empresa_id = $1`, empresa).
		Scan(&a.Plano, &a.PlanoNome, &a.Ciclo, &a.Servicos, &a.ValorPlano, &a.ValorServicos)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.somarTotal()
	return a, nil
}

// somarTotal preenche o total por mês: só no ciclo mensal, com o preço do plano e o dos serviços definidos.
func (a *AssinaturaEscolhida) somarTotal() {
	if a.Ciclo == cicloMensal && a.ValorPlano != nil && a.ValorServicos != nil {
		a.Total = num.Ptr(num.S2(num.TextoOuZero(*a.ValorPlano).Add(num.TextoOuZero(*a.ValorServicos))))
	}
}

// retomarCadastro atende o reenvio cuja resposta se perdeu: mesma chave, mesmo e-mail e a senha certa recebem a sessão da conta
// que já existe, pelo mesmo caminho do login. Senha errada, outra chave ou outro e-mail devolvem achou=false e seguem o cadastro
// comum, com a resposta de sempre, para não revelar nada. Só quem provou a senha fica sabendo que o conteúdo mudou. Falha
// passageira do login é devolvida como é: seguir o cadastro diria que o e-mail já está em uso.
func (s *Service) retomarCadastro(ctx context.Context, in CadastroInput) (tk Tokens, achou bool, err error) {
	if in.chaveRepeticao == "" {
		return tk, false, nil
	}
	var email, corpo string
	var assinatura *AssinaturaEscolhida
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var empresa uuid.UUID
		err := tx.QueryRow(ctx, `SELECT u.email, c.corpo, c.empresa_id FROM plataforma_cadastros c JOIN users u ON u.id = c.user_id WHERE c.hash = $1 AND c.criado_em > $2`,
			token.HashHex(in.chaveRepeticao), s.Now().Add(-repeticaoCadastro)).Scan(&email, &corpo, &empresa)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		assinatura, err = escolhaRegistrada(ctx, tx, empresa)
		return err
	})
	if err != nil || email == "" || texto.NormalizarEmail(email) != texto.NormalizarEmail(in.Email) {
		return tk, false, err
	}
	tk, err = s.Login(ctx, LoginInput{Email: in.Email, Senha: in.Senha})
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindUnauthorized {
		return Tokens{}, false, nil
	}
	if err != nil {
		return Tokens{}, true, err
	}
	if corpo != in.corpoRepeticao {
		s.descartarSessao(ctx, tk) // a sessão não vai para quem pediu: não fica aberta no servidor
		return Tokens{}, true, apperr.Conflict("A conta já foi criada com outros dados. Entre pela tela de acesso e confira o plano.")
	}
	if tk.Verificacao != nil {
		return Tokens{}, true, apperr.Conflict("A conta já foi criada. Entre pela tela de acesso.")
	}
	tk.Assinatura = assinatura
	return tk, true, nil
}
