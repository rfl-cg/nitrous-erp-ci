package plataforma

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
)

// SAAS-01A: o que o catálogo guarda de cada plano (nome, preço, limites e serviços) e o que as gravações do catálogo têm em comum.
// A empresa que mantém condições anteriores (plataforma_contratos) é resolvida no banco, por app_contrato_empresa().

const (
	// planoPadrao é o plano que o cadastro público atribui (iam, coluna tenants.plano): nunca sai de uso.
	planoPadrao = "essencial"
	msgCodigo   = "Use letras minúsculas, números e «_» (2 a 32 caracteres)."
)

// AoMudarPlano (no Service) é chamada depois de cada gravação que muda plano, catálogo ou contrato; a liberação de serviços a usa para
// esquecer o que tem em cache.
func (s *Service) planoMudou() {
	if s.AoMudarPlano != nil {
		s.AoMudarPlano()
	}
}

// planoTermos é uma linha do catálogo (também é o «antes» e o «depois» da auditoria). Valores em reais são texto, nunca ponto flutuante.
type planoTermos struct {
	Nome                  string   `json:"nome"`
	Descricao             string   `json:"descricao"`
	MaxUsuarios           *int     `json:"max_usuarios"`
	MaxLojas              *int     `json:"max_lojas"`
	Modulos               []string `json:"modulos"`
	Ordem                 int      `json:"ordem"`
	Ativo                 bool     `json:"ativo"`
	PrecoMensal           *string  `json:"preco_mensal"`
	PrecoAnual            *string  `json:"preco_anual"`
	MaxNotasMes           *int     `json:"max_notas_mes"`
	MaxMensagensMes       *int     `json:"max_mensagens_mes"`
	MaxIABRLMes           *string  `json:"max_ia_brl_mes"`
	MaxArmazenamentoBytes *int64   `json:"max_armazenamento_bytes"`
	Destaque              bool     `json:"destaque"`
	VisivelCadastro       bool     `json:"visivel_cadastro"`
	TodosServicos         bool     `json:"todos_servicos"`
}

// colunasTermos, na ordem de destinos().
const colunasTermos = `p.nome, p.descricao, p.max_usuarios, p.max_lojas, p.modulos, p.ordem, p.ativo, p.preco_mensal::text, p.preco_anual::text,
	p.max_notas_mes, p.max_mensagens_mes, p.max_ia_brl_mes::text, p.max_armazenamento_bytes, p.destaque, p.visivel_cadastro, p.todos_servicos`

func (t *planoTermos) destinos() []any {
	return []any{&t.Nome, &t.Descricao, &t.MaxUsuarios, &t.MaxLojas, &t.Modulos, &t.Ordem, &t.Ativo, &t.PrecoMensal, &t.PrecoAnual,
		&t.MaxNotasMes, &t.MaxMensagensMes, &t.MaxIABRLMes, &t.MaxArmazenamentoBytes, &t.Destaque, &t.VisivelCadastro, &t.TodosServicos}
}

func (t planoTermos) preencher(p *PlanoCatalogo) {
	if t.Modulos == nil {
		t.Modulos = []string{}
	}
	p.Nome, p.Descricao, p.MaxUsuarios, p.MaxLojas, p.Modulos, p.Ordem, p.Ativo = t.Nome, t.Descricao, t.MaxUsuarios, t.MaxLojas, t.Modulos, t.Ordem, t.Ativo
	p.PrecoMensal, p.PrecoAnual, p.MaxNotasMes, p.MaxMensagensMes, p.MaxIABRLMes = emReais(t.PrecoMensal), emReais(t.PrecoAnual), t.MaxNotasMes, t.MaxMensagensMes, emReais(t.MaxIABRLMes)
	p.MaxArmazenamentoBytes, p.Destaque, p.VisivelCadastro, p.TodosServicos = t.MaxArmazenamentoBytes, t.Destaque, t.VisivelCadastro, t.TodosServicos
}

// conferirPlano recusa (409) a gravação feita sobre um plano que mudou desde que a tela o leu; 404 quando ele deixou de existir.
func conferirPlano(ctx context.Context, tx pgx.Tx, codigo string, esperada *time.Time) error {
	return edicao.ConferirLinha(ctx, tx, esperada, "Plano", `SELECT atualizado_em FROM plataforma_planos WHERE codigo = $1 FOR UPDATE`, codigo)
}

// exigirServicos: plano ativo sem serviço nenhum e sem «todos» seria lido por app_plano_empresa() como «todos os módulos».
func exigirServicos(t planoTermos) error {
	if t.Ativo && !t.TodosServicos && len(t.Modulos) == 0 {
		return apperr.Invalid(map[string]string{"modulos": "Selecione «Todos os serviços» ou pelo menos um serviço."})
	}
	return nil
}

// lerTermos trava a linha do plano (até o fim da transação); existe=false quando não há plano com o código.
func lerTermos(ctx context.Context, tx pgx.Tx, codigo string) (t planoTermos, existe bool, err error) {
	err = tx.QueryRow(ctx, `SELECT `+colunasTermos+` FROM plataforma_planos p WHERE p.codigo = $1 FOR UPDATE`, codigo).Scan(t.destinos()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return planoTermos{}, false, nil
	}
	return t, err == nil, err
}

func gravarTermos(ctx context.Context, tx pgx.Tx, codigo string, t planoTermos) error {
	_, err := tx.Exec(ctx, `INSERT INTO plataforma_planos (codigo, nome, descricao, max_usuarios, max_lojas, modulos, ordem, ativo, preco_mensal, preco_anual,
		  max_notas_mes, max_mensagens_mes, max_ia_brl_mes, max_armazenamento_bytes, destaque, visivel_cadastro, todos_servicos)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::numeric,$10::numeric,$11,$12,$13::numeric,$14,$15,$16,$17)
		ON CONFLICT (codigo) DO UPDATE SET nome = EXCLUDED.nome, descricao = EXCLUDED.descricao, max_usuarios = EXCLUDED.max_usuarios,
		  max_lojas = EXCLUDED.max_lojas, modulos = EXCLUDED.modulos, ordem = EXCLUDED.ordem, ativo = EXCLUDED.ativo, preco_mensal = EXCLUDED.preco_mensal,
		  preco_anual = EXCLUDED.preco_anual, max_notas_mes = EXCLUDED.max_notas_mes, max_mensagens_mes = EXCLUDED.max_mensagens_mes,
		  max_ia_brl_mes = EXCLUDED.max_ia_brl_mes, max_armazenamento_bytes = EXCLUDED.max_armazenamento_bytes, destaque = EXCLUDED.destaque,
		  visivel_cadastro = EXCLUDED.visivel_cadastro, todos_servicos = EXCLUDED.todos_servicos, atualizado_em = now()`,
		codigo, t.Nome, t.Descricao, t.MaxUsuarios, t.MaxLojas, t.Modulos, t.Ordem, t.Ativo, t.PrecoMensal, t.PrecoAnual,
		t.MaxNotasMes, t.MaxMensagensMes, t.MaxIABRLMes, t.MaxArmazenamentoBytes, t.Destaque, t.VisivelCadastro, t.TodosServicos)
	return err
}

// termosDe aplica a entrada sobre o que existe. Sem «comercial», as condições comerciais ficam como estão; a lista de módulos vazia
// quer dizer «todos» (como o console sempre gravou), a não ser que ela não tenha mudado.
func termosDe(antes planoTermos, existia bool, in PlanoEntrada) (planoTermos, error) {
	t := antes
	if !existia {
		t = planoTermos{VisivelCadastro: true, Modulos: []string{}, TodosServicos: len(in.Modulos) == 0}
	}
	t.Nome, t.Descricao, t.MaxUsuarios, t.MaxLojas, t.Ordem, t.Ativo = in.Nome, strings.TrimSpace(in.Descricao), in.MaxUsuarios, in.MaxLojas, in.Ordem, in.Ativo
	modulos := num.Unicos(append([]string{}, in.Modulos...))
	if existia && !mesmosCodigos(antes.Modulos, modulos) {
		t.TodosServicos = len(modulos) == 0
	}
	t.Modulos = modulos
	if c := in.Comercial; c != nil {
		f := apperr.Fields{}
		// preço ausente mantém o gravado; retirar é explícito (texto vazio)
		if c.PrecoMensal != nil {
			t.PrecoMensal = valorComercial(f, "preco_mensal", c.PrecoMensal, t.PrecoMensal, 1_000_000)
		}
		if c.PrecoAnual != nil {
			t.PrecoAnual = valorComercial(f, "preco_anual", c.PrecoAnual, t.PrecoAnual, 12_000_000)
		}
		t.MaxIABRLMes = valorComercial(f, "max_ia_brl_mes", c.MaxIABRLMes, t.MaxIABRLMes, 1_000_000)
		if err := f.Err(); err != nil {
			return t, err
		}
		t.MaxNotasMes, t.MaxMensagensMes, t.MaxArmazenamentoBytes = c.MaxNotasMes, c.MaxMensagensMes, c.MaxArmazenamentoBytes
		t.Destaque, t.VisivelCadastro, t.TodosServicos = c.Destaque, c.VisivelCadastro, c.TodosServicos
	}
	if t.TodosServicos {
		t.Modulos = []string{}
	}
	return t, nil
}

// valorComercial lê um valor em reais (texto); vazio = não informado. Repetir o que está gravado (ou a forma com 2 casas, que é a que a
// API mostra) mantém o valor gravado: um preço antigo com mais casas não muda nem é recusado.
func valorComercial(f apperr.Fields, campo string, v, gravado *string, max int64) *string {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil
	}
	if gravado != nil {
		if d, ok := num.Texto(*v); ok {
			if g := num.DecOuZero(*gravado); d.Equal(g) || d.Equal(g.Round(2)) {
				return gravado
			}
		}
	}
	n := len(f)
	d := num.Moeda(f, campo, *v)
	if len(f) == n && (d.IsNegative() || d.GreaterThan(decimal.NewFromInt(max))) {
		f.Add(campo, "Valor fora do permitido.")
	}
	return num.Ptr(num.S2(d))
}

// emReais mostra um valor gravado sempre com 2 casas.
func emReais(v *string) *string {
	if v == nil {
		return nil
	}
	return num.Ptr(num.S2(num.DecOuZero(*v)))
}

// precoPiora é a regra única de preço do catálogo e de «Custos» (vazio e zero = sem preço): quem já contratou é afetado quando o preço
// sobe, passa a existir ou é retirado (retirar e informar de novo cobraria mais sem aviso). Só a redução alcança sem proteção.
func precoPiora(antes, depois *string) bool {
	valor := func(v *string) decimal.Decimal {
		if v == nil {
			return decimal.Zero
		}
		return num.DecOuZero(*v)
	}
	a, d := valor(antes), valor(depois)
	return !a.Equal(d) && (a.IsZero() || d.IsZero() || d.GreaterThan(a))
}

func precoAfetado(antes, depois planoTermos) bool {
	return precoPiora(antes.PrecoMensal, depois.PrecoMensal) || precoPiora(antes.PrecoAnual, depois.PrecoAnual)
}

// piora diz se passar de «antes» para «depois» tira limite ou serviço, ou afeta o preço, de quem já contratou.
func piora(catalogo []ServicoCatalogo, antes, depois planoTermos) bool {
	return len(limitesMenores(antes, depois)) > 0 || len(servicosPerdidos(catalogo, antes, depois)) > 0 || precoAfetado(antes, depois)
}

func mesmosCodigos(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// mesmoValor compara dois valores em reais («99» e «99.00» são o mesmo).
func mesmoValor(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return num.DecOuZero(*a).Equal(num.DecOuZero(*b))
}

// mesmasCondicoes diz se preço, limites e serviços não mudaram (o que o contrato congelado guarda).
func (t planoTermos) mesmasCondicoes(o planoTermos) bool {
	return mesmoValor(t.PrecoMensal, o.PrecoMensal) && mesmoValor(t.PrecoAnual, o.PrecoAnual) && mesmoValor(t.MaxIABRLMes, o.MaxIABRLMes) &&
		num.IgualPtr(t.MaxUsuarios, o.MaxUsuarios) && num.IgualPtr(t.MaxLojas, o.MaxLojas) && num.IgualPtr(t.MaxNotasMes, o.MaxNotasMes) &&
		num.IgualPtr(t.MaxMensagensMes, o.MaxMensagensMes) && num.IgualPtr(t.MaxArmazenamentoBytes, o.MaxArmazenamentoBytes) &&
		t.TodosServicos == o.TodosServicos && mesmosCodigos(t.Modulos, o.Modulos)
}

// congelarContratos grava as condições ATUAIS do plano para as empresas dele que ainda não mantêm condições anteriores.
func congelarContratos(ctx context.Context, tx pgx.Tx, codigo string) error {
	_, err := tx.Exec(ctx, `INSERT INTO plataforma_contratos (empresa_id, plano, preco_mensal, preco_anual, max_usuarios, max_lojas, max_notas_mes,
		  max_mensagens_mes, max_ia_brl_mes, max_armazenamento_bytes, todos_servicos, modulos)
		SELECT t.id, p.codigo, p.preco_mensal, p.preco_anual, p.max_usuarios, p.max_lojas, p.max_notas_mes,
		  p.max_mensagens_mes, p.max_ia_brl_mes, p.max_armazenamento_bytes, p.todos_servicos, p.modulos
		FROM app_console_tenants() t JOIN plataforma_planos p ON p.codigo = t.plano WHERE p.codigo = $1
		ON CONFLICT (empresa_id) DO UPDATE SET (plano, preco_mensal, preco_anual, max_usuarios, max_lojas, max_notas_mes, max_mensagens_mes,
		  max_ia_brl_mes, max_armazenamento_bytes, todos_servicos, modulos, desde)
		  = (EXCLUDED.plano, EXCLUDED.preco_mensal, EXCLUDED.preco_anual, EXCLUDED.max_usuarios, EXCLUDED.max_lojas, EXCLUDED.max_notas_mes,
		  EXCLUDED.max_mensagens_mes, EXCLUDED.max_ia_brl_mes, EXCLUDED.max_armazenamento_bytes, EXCLUDED.todos_servicos, EXCLUDED.modulos, now())
		WHERE plataforma_contratos.plano <> EXCLUDED.plano`, codigo)
	return err
}

// nomeLivre recusa nome repetido (sem distinguir maiúsculas). tabela é um nome fixo do código, nunca entrada do usuário.
func nomeLivre(ctx context.Context, tx pgx.Tx, tabela, codigo, nome string) error {
	var usado bool
	// x:ok sql: tabela é constante passada pelos chamadores do pacote; nome e código vão em $n
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+tabela+` WHERE lower(btrim(nome)) = lower($1) AND codigo <> $2)`, nome, codigo).Scan(&usado); err != nil {
		return err
	}
	if usado {
		return apperr.Invalid(map[string]string{"nome": "Este nome já está em uso."})
	}
	return nil
}

// podeSairDeUso confere o que impede arquivar ou excluir: o plano dos cadastros novos e o último plano ativo.
func podeSairDeUso(ctx context.Context, tx pgx.Tx, codigo string) error {
	if codigo == planoPadrao {
		return apperr.Conflict("Este é o plano dos cadastros novos: ele não pode ser arquivado nem excluído.")
	}
	var outros bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_planos WHERE ativo AND codigo <> $1)`, codigo).Scan(&outros); err != nil {
		return err
	}
	if !outros {
		return apperr.Conflict("É preciso manter ao menos um plano ativo.")
	}
	return nil
}
