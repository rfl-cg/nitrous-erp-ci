package mensageria

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
)

// CH: modelos de texto das mensagens a clientes. Um por tipo e empresa; sem linha vale o padrão do sistema. As variáveis usam
// chaves ({cliente}); variável desconhecida é recusada ao salvar. Toda mensagem a cliente leva o aviso de saída (RodapeSair).

// RodapeSair é acrescentado a toda mensagem de modelo (opt-out: responder SAIR revoga o consentimento).
const RodapeSair = "Para não receber mais mensagens, responda SAIR."

type ModeloTipo struct {
	Tipo      string
	Nome      string
	Padrao    string
	Variaveis []string
	Exemplo   map[string]string
}

var modelosTipos = []ModeloTipo{
	{"pedido", "Envio do pedido (PDF)", "Olá, {cliente}. Segue o seu pedido nº {numero}, no valor de {total}, da {empresa}. Em caso de dúvida, responda a esta mensagem.",
		[]string{"cliente", "empresa", "numero", "total", "data", "vendedor", "link"},
		map[string]string{"cliente": "Maria", "empresa": "Loja Exemplo", "numero": "1234", "total": "R$ 350,00", "data": "01/12/2026", "vendedor": "João", "link": "https://app.exemplo.test/p/abc"}},
	{"orcamento", "Envio do orçamento (PDF)", "Olá, {cliente}. Segue o orçamento nº {numero}, no valor de {total}, da {empresa}. Ficamos à disposição para concluir o pedido.",
		[]string{"cliente", "empresa", "numero", "total", "data", "vendedor", "link"},
		map[string]string{"cliente": "Maria", "empresa": "Loja Exemplo", "numero": "1234", "total": "R$ 350,00", "data": "01/12/2026", "vendedor": "João", "link": "https://app.exemplo.test/p/abc"}},
	{"cobranca", "Lembrete de pagamento", "Olá, {cliente}. Lembramos da conta nº {numero}, de {valor}, com vencimento em {vencimento}. Caso o pagamento já tenha sido feito, desconsidere este aviso. {empresa}",
		[]string{"cliente", "empresa", "numero", "valor", "vencimento", "atraso", "total"},
		map[string]string{"cliente": "Maria", "empresa": "Loja Exemplo", "numero": "88", "valor": "R$ 120,00", "vencimento": "05/12/2026", "atraso": "0", "total": "R$ 120,00"}},
	{"situacao", "Aviso de mudança de situação", "Olá, {cliente}. Seu pedido nº {numero} na {empresa} foi atualizado: {situacao}.\n{link}",
		[]string{"cliente", "empresa", "numero", "situacao", "data", "link"},
		map[string]string{"cliente": "Maria", "empresa": "Loja Exemplo", "numero": "1234", "situacao": "Entregue", "data": "01/12/2026", "link": "https://app.exemplo.test/p/abc"}},
}

func modeloTipo(tipo string) (ModeloTipo, bool) {
	for _, m := range modelosTipos {
		if m.Tipo == tipo {
			return m, true
		}
	}
	return ModeloTipo{}, false
}

var reVariavel = regexp.MustCompile(`\{([a-z_]+)\}`)

// Renderizar troca as variáveis e acrescenta o aviso de saída.
func Renderizar(texto string, vars map[string]string) string {
	t := reVariavel.ReplaceAllStringFunc(texto, func(m string) string {
		if v, ok := vars[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})
	t = strings.TrimSpace(t)
	if !strings.Contains(strings.ToUpper(t), "SAIR") {
		t += "\n\n" + RodapeSair
	}
	return t
}

type Modelo struct {
	Tipo      string            `json:"tipo" enum:"pedido,orcamento,cobranca,situacao"`
	Nome      string            `json:"nome"`
	Texto     string            `json:"texto"`
	Padrao    string            `json:"padrao" doc:"Texto padrão do sistema"`
	Editado   bool              `json:"editado" doc:"A empresa alterou o texto padrão"`
	Variaveis []string          `json:"variaveis" doc:"Variáveis aceitas, sem as chaves"`
	Previa    string            `json:"previa" doc:"O texto com dados de exemplo e o aviso de saída"`
	Exemplo   map[string]string `json:"-"`
}

// Modelos lista os quatro modelos (o salvo ou o padrão).
func (s *Service) Modelos(ctx context.Context) ([]Modelo, error) {
	if err := s.exigir(ctx); err != nil {
		return nil, err
	}
	salvos := map[string]string{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tipo, texto FROM msg_modelos`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t, x string
			if err := rows.Scan(&t, &x); err != nil {
				return err
			}
			salvos[t] = x
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	out := make([]Modelo, 0, len(modelosTipos))
	for _, m := range modelosTipos {
		x, ed := salvos[m.Tipo]
		if !ed {
			x = m.Padrao
		}
		out = append(out, Modelo{Tipo: m.Tipo, Nome: m.Nome, Texto: x, Padrao: m.Padrao, Editado: ed, Variaveis: m.Variaveis, Previa: Renderizar(x, m.Exemplo)})
	}
	return out, nil
}

// SalvarModelo troca o texto de um tipo; texto vazio volta ao padrão.
func (s *Service) SalvarModelo(ctx context.Context, tipo, texto string) (Modelo, error) {
	if err := s.exigir(ctx); err != nil {
		return Modelo{}, err
	}
	mt, ok := modeloTipo(tipo)
	if !ok {
		return Modelo{}, apperr.InvalidMsg("Tipo de modelo desconhecido.")
	}
	texto = strings.TrimSpace(texto)
	if texto != "" {
		if utf8.RuneCountInString(texto) > 1500 {
			return Modelo{}, apperr.InvalidMsg("O texto excede 1.500 caracteres.")
		}
		for _, m := range reVariavel.FindAllStringSubmatch(texto, -1) {
			if !slices.Contains(mt.Variaveis, m[1]) {
				return Modelo{}, apperr.InvalidMsg("A variável {" + m[1] + "} não existe neste modelo. Use: {" + strings.Join(mt.Variaveis, "}, {") + "}.")
			}
		}
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if texto == "" {
			_, err := tx.Exec(ctx, `DELETE FROM msg_modelos WHERE tipo = $1`, tipo)
			if err != nil {
				return err
			}
			return audit.Log(ctx, tx, "modelo_mensagem", uuid.NewSHA1(uuid.NameSpaceOID, []byte(tipo)), "padrao", map[string]any{"tipo": tipo})
		}
		id := uuid.Must(uuid.NewV7())
		_, err := tx.Exec(ctx, `INSERT INTO msg_modelos (id, tenant_id, tipo, texto, atualizado_por) VALUES ($1, app_tenant(), $2, $3, $4)
			ON CONFLICT (tenant_id, tipo) DO UPDATE SET texto = EXCLUDED.texto, atualizado_por = EXCLUDED.atualizado_por, atualizado_em = now()`, id, tipo, texto, p.Nome)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "modelo_mensagem", id, "salvo", map[string]any{"tipo": tipo})
	})
	if err != nil {
		return Modelo{}, err
	}
	todos, err := s.Modelos(ctx)
	if err != nil {
		return Modelo{}, err
	}
	for _, m := range todos {
		if m.Tipo == tipo {
			return m, nil
		}
	}
	return Modelo{}, nil
}

// TextoDoModelo devolve o texto do tipo (o salvo ou o padrão) para quem monta mensagens automáticas. Sem permissão própria.
func (s *Service) TextoDoModelo(ctx context.Context, tipo string) (string, error) {
	mt, ok := modeloTipo(tipo)
	if !ok {
		return "", apperr.InvalidMsg("Tipo de modelo desconhecido.")
	}
	if t, ok, err := s.TextoSalvo(ctx, tipo); err != nil || ok {
		return t, err
	}
	return mt.Padrao, nil
}

// TextoSalvo devolve o texto que a empresa salvou para o tipo; ok=false quando ela nunca mexeu (vale o comportamento antigo).
func (s *Service) TextoSalvo(ctx context.Context, tipo string) (string, bool, error) {
	var t string
	achou := true
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o ErrNoRows é tratado aqui dentro: o Tx o converteria em «não encontrado»
		err := tx.QueryRow(ctx, `SELECT texto FROM msg_modelos WHERE tipo = $1`, tipo).Scan(&t)
		if err == pgx.ErrNoRows {
			achou = false
			return nil
		}
		return err
	})
	return t, achou && err == nil, err
}
