package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

// Migração pela API oficial do GestãoClick (I-21). O dono da conta gera os tokens no GestãoClick e cola na tela; eles ficam
// cifrados por empresa (cofre de platform/segredo, subchave própria) e nunca voltam pela API. A execução roda em segundo plano,
// recurso por recurso e página por página: cada página grava numa transação, com o cursor e o progresso juntos, então uma queda
// recomeça da página em que parou. O mapa de ids externos (migracao_gc_ids) faz a reexecução não duplicar nada.

// gcConfig é a parte da API do GestãoClick no service (ligada em app.go).
type gcConfig struct {
	cofre     *segredo.Cofre
	baseURL   string
	intervalo time.Duration
	rodando   jobs.Registro // execuções que ESTE processo está rodando
	ritmos    sync.Map      // empresa -> *gestaoclick.Ritmo: prévia, contagem e execução dividem o limite de requisições
	// fotosLocais libera endereço local e HTTP no download das fotos (só fora da produção)
	fotosLocais bool
}

// ConfigurarGestaoClick liga a migração pela API: o cofre (subchave própria), o endereço da API e o intervalo mínimo entre
// requisições (zero = o padrão do cliente; negativo = sem intervalo, só nos testes).
func (s *Service) ConfigurarGestaoClick(cofre *segredo.Cofre, baseURL string, intervalo time.Duration) {
	if cofre != nil {
		if k, err := cofre.Derivar(rotuloCofreGestaoClick); err == nil {
			s.gc.cofre = k
		} else {
			// configuração na subida do servidor: não há requisição, empresa nem usuário (fica no teto do check-registro)
			slog.Error("migração: não foi possível derivar a chave do GestãoClick", "err", err)
		}
	}
	s.gc.baseURL = baseURL
	s.gc.intervalo = intervalo
}

// ---------- Tipos ----------

type LojaGC struct {
	ID   string `json:"id"`
	Nome string `json:"nome"`
}

// ConexaoGC é o que a tela sabe da conexão. Os tokens nunca saem: só o final do access-token, para reconhecer qual é.
type ConexaoGC struct {
	Configurada   bool                 `json:"configurada"`
	FinalAccess   string               `json:"final_access" doc:"Os últimos 4 caracteres do access-token (o resto nunca é devolvido)"`
	TestadoEm     *time.Time           `json:"testado_em"`
	TesteOK       *bool                `json:"teste_ok"`
	TesteMensagem string               `json:"teste_mensagem"`
	LojasGC       []LojaGC             `json:"lojas_gc" doc:"As lojas que os tokens acessam no GestãoClick (do último teste)"`
	MapaLojas     map[string]uuid.UUID `json:"mapa_lojas" doc:"id da loja no GestãoClick → loja do Nitrous"`
	AtualizadoEm  *time.Time           `json:"atualizado_em"`
}

type ConexaoGCInput struct {
	AccessToken       string `json:"access_token" minLength:"8" maxLength:"200" writeOnly:"true" doc:"Access Token da tela Integração via API do GestãoClick"`
	SecretAccessToken string `json:"secret_access_token" minLength:"8" maxLength:"200" writeOnly:"true" doc:"Secret Access Token da mesma tela"`
}

type MapaLojasInput struct {
	MapaLojas map[string]uuid.UUID `json:"mapa_lojas" doc:"id da loja no GestãoClick → loja do Nitrous. Loja fora do mapa não é migrada"`
}

// OpcoesGC são as escolhas da execução.
type OpcoesGC struct {
	HistoricoDesde   string     `json:"historico_desde,omitempty" required:"false" doc:"AAAA-MM-DD: histórico (vendas, compras, notas, financeiro quitado) a partir deste dia. Vazio: todo o histórico (notas de entrada: desde 2015)"`
	ContaBancariaID  *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" doc:"Contas em aberto: conta bancária (vazio: a primeira de cada loja)"`
	FormaPagamentoID *uuid.UUID `json:"forma_pagamento_id,omitempty" required:"false" doc:"Contas em aberto: forma de pagamento quando o nome do GestãoClick não existe no Nitrous (vazio: a primeira disponível)"`
	ContasDesde      string     `json:"contas_desde,omitempty" required:"false" doc:"Contas em aberto: AAAA-MM-DD. Entram em aberto as vencidas a partir deste dia e as a vencer; as mais antigas constam apenas no histórico. Vazio: 90 dias antes do dia da migração"`
	// SEG-37: o teto da lista é conferido em validarOpcoesDeContas
	ContasDesmarcadas []string `json:"contas_desmarcadas,omitempty" required:"false" maxItems:"5000" doc:"Contas em aberto: ids (GestãoClick) das vencidas já pagas; não entram em aberto, apenas no histórico"`
	// SobrescreverEditados: ver api_marca.go
	SobrescreverEditados bool `json:"sobrescrever_editados,omitempty" required:"false" doc:"Ao executar novamente: importar a versão do GestãoClick também para cadastros, produtos e serviços alterados ou excluídos no Nitrous depois da última migração (a alteração feita no Nitrous é perdida). Padrão: não; eles são mantidos"`
}

type ExecucaoGCInput struct {
	Recursos  []string             `json:"recursos" maxItems:"500" minItems:"1" doc:"O que migrar (consulte recursos_migracao_gestaoclick). A ordem informada é indiferente: a execução segue a ordem das dependências"`
	MapaLojas map[string]uuid.UUID `json:"mapa_lojas,omitempty" required:"false" doc:"id da loja no GestãoClick → loja do Nitrous. Vazio: o mapa salvo na conexão"`
	Opcoes    OpcoesGC             `json:"opcoes,omitempty" required:"false"`
}

// ImpedimentoGC é o que falta no Nitrous para as contas em aberto de uma loja serem lançadas.
type ImpedimentoGC struct {
	LojaID   uuid.UUID `json:"loja_id"`
	Loja     string    `json:"loja" doc:"Nome da loja no Nitrous"`
	Onde     string    `json:"onde" enum:"contas,formas,plano,extras" doc:"Aba de Financeiro onde se corrige"`
	Mensagem string    `json:"mensagem"`
}

type ProgressoGC struct {
	Recurso     string `json:"recurso"`
	Titulo      string `json:"titulo"`
	Status      string `json:"status" enum:"pendente,executando,concluido" doc:"concluido: todas as páginas lidas"`
	Total       int    `json:"total" doc:"Registros no GestãoClick (soma das lojas)"`
	Lidos       int    `json:"lidos"`
	Criados     int    `json:"criados"`
	Atualizados int    `json:"atualizados"`
	Ignorados   int    `json:"ignorados" doc:"Já migrados e sem alteração, ou sem nada a migrar (saldo zero)"`
	Erros       int    `json:"erros"`
	Historico   int    `json:"historico" doc:"Salvos apenas para consulta (contas em aberto antigas ou desmarcadas)"`
	Avisos      int    `json:"avisos" doc:"Importados com diferença em relação ao GestãoClick (código repetido, saldo negativo…): consulte o relatório"`
}

type ErroGC struct {
	Recurso   string `json:"recurso"`
	LojaGC    string `json:"loja_gc"`
	ExternoID string `json:"externo_id" doc:"id do registro no GestãoClick"`
	Ref       string `json:"ref" doc:"Nome, código ou número do registro"`
	Campo     string `json:"campo"`
	Mensagem  string `json:"mensagem"`
}

type ExecucaoGC struct {
	ID            uuid.UUID            `json:"id"`
	Status        string               `json:"status" enum:"pendente,executando,concluida,cancelada,interrompida" doc:"interrompida: parou por falha (rede, limite do GestãoClick, reinício); «retomar» continua da página em que parou"`
	Recursos      []string             `json:"recursos"`
	MapaLojas     map[string]uuid.UUID `json:"mapa_lojas"`
	Opcoes        OpcoesGC             `json:"opcoes"`
	Progresso     []ProgressoGC        `json:"progresso"`
	Mensagem      string               `json:"mensagem" doc:"Por que parou (interrompida) ou um resumo"`
	Cancelando    bool                 `json:"cancelando"`
	QtdErros      int                  `json:"qtd_erros"`
	Erros         []ErroGC             `json:"erros" doc:"Primeiros erros (o relatório lista todos)"`
	CriadoPorNome string               `json:"criado_por_nome"`
	CriadoEm      time.Time            `json:"criado_em"`
	AtualizadoEm  time.Time            `json:"atualizado_em"`
	ConcluidoEm   *time.Time           `json:"concluido_em"`
}

type cursorGC struct {
	Recurso string `json:"recurso"`
	Unidade int    `json:"unidade"`
	Pagina  int    `json:"pagina"`
}

// validarOpcoesDeContas confere o corte e a lista de desmarcadas e, no corte vazio, fixa a data do dia (a execução retomada
// noutro dia não muda de regra).
func validarOpcoesDeContas(o *OpcoesGC) error {
	f := apperr.Fields{}
	if !texto.CabeLista(f, "opcoes.contas_desmarcadas", len(o.ContasDesmarcadas), texto.MaxContasDesmarcadas, "A lista de contas desmarcadas") {
		return f.Err()
	}
	if d := strings.TrimSpace(o.ContasDesde); d != "" {
		if _, ok := br.DataISO(d); !ok {
			return apperr.Invalid(map[string]string{"opcoes.contas_desde": br.MsgDataNoFormato})
		}
		o.ContasDesde = d
	} else {
		o.ContasDesde = corteDe(OpcoesGC{}, br.Hoje())
	}
	return nil
}

// ---------- Conexão ----------

const execucaoPerdidaApos = 5 * time.Minute

// rotuloCofreGestaoClick é o rótulo da subchave dos tokens do GestãoClick.
const rotuloCofreGestaoClick = "nitrous-gestaoclick"

func contextoSegredo(tenant uuid.UUID, qual string) string {
	return "gestaoclick:" + tenant.String() + ":" + qual
}

func (s *Service) exigirGC(ctx context.Context) error {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return err
	}
	if s.gc.cofre == nil {
		return apperr.Conflict("O armazenamento dos tokens não está configurado neste servidor (NITROUS_FISCAL_KEY).")
	}
	return nil
}

func (s *Service) ObterConexaoGC(ctx context.Context) (ConexaoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return ConexaoGC{}, err
	}
	var out ConexaoGC
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerConexao(ctx, tx)
		return err
	})
	return out, err
}

func lerConexao(ctx context.Context, tx pgx.Tx) (ConexaoGC, error) {
	out := ConexaoGC{LojasGC: []LojaGC{}, MapaLojas: map[string]uuid.UUID{}}
	var lojas, mapa []byte
	var atualizado time.Time
	err := tx.QueryRow(ctx, `SELECT final_access, testado_em, teste_ok, teste_mensagem, lojas_gc, mapa_lojas, updated_at FROM migracao_gc_conexoes`).
		Scan(&out.FinalAccess, &out.TestadoEm, &out.TesteOK, &out.TesteMensagem, &lojas, &mapa, &atualizado)
	if err == pgx.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Configurada = true
	out.AtualizadoEm = &atualizado
	if err := db.DecodificarJSON(lojas, &out.LojasGC, "migracao_gc_conexoes.lojas_gc"); err != nil {
		return out, err
	}
	if err := db.DecodificarJSON(mapa, &out.MapaLojas, "migracao_gc_conexoes.mapa_lojas"); err != nil {
		return out, err
	}
	if out.LojasGC == nil {
		out.LojasGC = []LojaGC{}
	}
	if out.MapaLojas == nil {
		out.MapaLojas = map[string]uuid.UUID{}
	}
	return out, nil
}

// SalvarConexaoGC guarda os tokens cifrados (substitui os anteriores e apaga o resultado do último teste).
func (s *Service) SalvarConexaoGC(ctx context.Context, in ConexaoGCInput) (ConexaoGC, error) {
	if err := s.exigirGC(ctx); err != nil {
		return ConexaoGC{}, err
	}
	in.AccessToken, in.SecretAccessToken = strings.TrimSpace(in.AccessToken), strings.TrimSpace(in.SecretAccessToken)
	f := apperr.Fields{}
	if len(in.AccessToken) < 8 || strings.ContainsAny(in.AccessToken, " \t\r\n") {
		f.Add("access_token", "Informe o Access Token completo, como aparece no GestãoClick.")
	}
	if len(in.SecretAccessToken) < 8 || strings.ContainsAny(in.SecretAccessToken, " \t\r\n") {
		f.Add("secret_access_token", "Informe o Secret Access Token completo, como aparece no GestãoClick.")
	}
	if err := f.Err(); err != nil {
		return ConexaoGC{}, err
	}
	pr := authctx.Atual(ctx)
	acc, err := s.gc.cofre.Cifrar([]byte(in.AccessToken), contextoSegredo(pr.TenantID, "access"))
	if err != nil {
		return ConexaoGC{}, err
	}
	sec, err := s.gc.cofre.Cifrar([]byte(in.SecretAccessToken), contextoSegredo(pr.TenantID, "secret"))
	if err != nil {
		return ConexaoGC{}, err
	}
	final := in.AccessToken[len(in.AccessToken)-4:]
	var out ConexaoGC
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO migracao_gc_conexoes (tenant_id, access_token, secret_token, final_access, updated_by)
			VALUES (app_tenant(), $1, $2, $3, $4)
			ON CONFLICT (tenant_id) DO UPDATE SET access_token = EXCLUDED.access_token, secret_token = EXCLUDED.secret_token, final_access = EXCLUDED.final_access,
				testado_em = NULL, teste_ok = NULL, teste_mensagem = '', updated_by = EXCLUDED.updated_by, updated_at = now()`, acc, sec, final, pr.AtorID()); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "migracao_gestaoclick", uuid.Nil, "tokens_salvos", map[string]any{"final_access": final}); err != nil {
			return err
		}
		out, err = lerConexao(ctx, tx)
		return err
	})
	return out, err
}

// RemoverConexaoGC apaga os tokens (as execuções e o que já foi migrado ficam).
func (s *Service) RemoverConexaoGC(ctx context.Context) error {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ativa bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migracao_gc_execucoes WHERE tipo = 'migracao' AND status IN ('pendente','executando'))`).Scan(&ativa); err != nil {
			return err
		}
		if ativa {
			return apperr.Conflict("Há uma migração em andamento: cancele-a antes de remover os tokens.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_conexoes`); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", uuid.Nil, "tokens_removidos", nil)
	})
}

// cliente decifra os tokens e monta o cliente da API (só dentro do servidor; nunca sai daqui). tentativas = 0 usa o padrão
// do cliente (6, com recuo exponencial); o teste da conexão usa menos, para a pessoa ter a resposta logo.
func (s *Service) cliente(ctx context.Context, tentativas int) (*gestaoclick.Cliente, error) {
	if s.gc.cofre == nil {
		return nil, apperr.Conflict("O armazenamento dos tokens não está configurado neste servidor (NITROUS_FISCAL_KEY).")
	}
	pr := authctx.Atual(ctx)
	var acc, sec []byte
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT access_token, secret_token FROM migracao_gc_conexoes`).Scan(&acc, &sec)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.InvalidMsg("Informe os tokens do GestãoClick em «Conectar pela API».")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	a, err := s.gc.cofre.Decifrar(acc, contextoSegredo(pr.TenantID, "access"))
	if err != nil {
		return nil, apperr.Conflict("Não foi possível abrir os tokens armazenados. Informe-os novamente.")
	}
	b, err := s.gc.cofre.Decifrar(sec, contextoSegredo(pr.TenantID, "secret"))
	if err != nil {
		return nil, apperr.Conflict("Não foi possível abrir os tokens armazenados. Informe-os novamente.")
	}
	ritmo, _ := s.gc.ritmos.LoadOrStore(pr.TenantID, &gestaoclick.Ritmo{})
	return gestaoclick.Novo(gestaoclick.Credenciais{AccessToken: string(a), SecretAccessToken: string(b)}, gestaoclick.Opcoes{BaseURL: s.gc.baseURL, Intervalo: s.gc.intervalo, Tentativas: tentativas, Ritmo: ritmo.(*gestaoclick.Ritmo)}), nil
}

// mensagemGC traduz o erro do cliente para a pessoa (sem detalhes técnicos nem tokens).
func mensagemGC(err error) string {
	switch {
	case errors.Is(err, gestaoclick.ErrCredenciais):
		return "O GestãoClick recusou os tokens. Confira se o Access Token e o Secret Access Token copiados estão corretos e ativos."
	case errors.Is(err, gestaoclick.ErrPlano):
		return "O plano do GestãoClick não permite a integração via API. É preciso um plano com a API liberada."
	case errors.Is(err, gestaoclick.ErrPermissao):
		return "O usuário dos tokens não tem permissão para ler este recurso no GestãoClick."
	case errors.Is(err, gestaoclick.ErrLimite):
		return "O GestãoClick limitou as requisições (por segundo ou o limite diário). Retome mais tarde: a migração continua de onde parou."
	case errors.Is(err, gestaoclick.ErrIndisponivel):
		return "O GestãoClick não respondeu. Tente novamente em alguns minutos: a migração continua de onde parou."
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "A conexão com o GestãoClick foi interrompida."
	}
	if ae, ok := apperr.As(err); ok {
		return ae.Msg
	}
	return "Não foi possível comunicar com o GestãoClick."
}

// TestarConexaoGC lê as lojas que os tokens acessam e guarda o resultado (sem gravar nada nos cadastros).
func (s *Service) TestarConexaoGC(ctx context.Context) (ConexaoGC, error) {
	if err := s.exigirGC(ctx); err != nil {
		return ConexaoGC{}, err
	}
	cli, err := s.cliente(ctx, 2)
	if err != nil {
		return ConexaoGC{}, err
	}
	lojas, gerr := cli.Lojas(ctx)
	ok := gerr == nil
	msg := ""
	lista := []LojaGC{}
	if ok {
		for _, l := range lojas {
			lista = append(lista, LojaGC{ID: l.ID.S(), Nome: l.Nome.S()})
		}
		msg = fmt.Sprintf("Conectado: %s no GestãoClick.", texto.Plural(len(lista), "loja", "lojas"))
	} else {
		msg = mensagemGC(gerr)
		slog.InfoContext(ctx, "migração: teste da conexão com o GestãoClick falhou", "erro", gerr)
	}
	var out ConexaoGC
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lj, _ := json.Marshal(lista)
		q := `UPDATE migracao_gc_conexoes SET testado_em = now(), teste_ok = $1, teste_mensagem = $2, updated_at = now()`
		args := []any{ok, msg}
		if ok {
			q += `, lojas_gc = $3`
			args = append(args, lj)
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "migracao_gestaoclick", authctx.Atual(ctx).TenantID, "conexao_testada", map[string]any{"ok": ok}); err != nil {
			return err
		}
		var err error
		out, err = lerConexao(ctx, tx)
		return err
	})
	return out, err
}

// SalvarMapaLojasGC guarda qual loja do Nitrous recebe cada loja do GestãoClick.
func (s *Service) SalvarMapaLojasGC(ctx context.Context, in MapaLojasInput) (ConexaoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return ConexaoGC{}, err
	}
	var out ConexaoGC
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := conferirMapa(ctx, tx, in.MapaLojas); err != nil {
			return err
		}
		m, _ := json.Marshal(limparMapa(in.MapaLojas))
		tag, err := tx.Exec(ctx, `UPDATE migracao_gc_conexoes SET mapa_lojas = $1, updated_at = now()`, m)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.InvalidMsg("Informe os tokens do GestãoClick em «Conectar pela API».")
		}
		if err := audit.Log(ctx, tx, "migracao_gestaoclick", authctx.Atual(ctx).TenantID, "mapa_salvo", nil); err != nil {
			return err
		}
		out, err = lerConexao(ctx, tx)
		return err
	})
	return out, err
}

func limparMapa(m map[string]uuid.UUID) map[string]uuid.UUID {
	out := map[string]uuid.UUID{}
	for k, v := range m {
		if strings.TrimSpace(k) != "" && v != uuid.Nil {
			out[strings.TrimSpace(k)] = v
		}
	}
	return out
}

// conferirMapa exige lojas ativas da empresa que o usuário acessa (o RLS já esconde as de outra empresa).
func conferirMapa(ctx context.Context, tx pgx.Tx, m map[string]uuid.UUID) error {
	for gc, loja := range limparMapa(m) {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1 AND ativo)`, loja).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"mapa_lojas": "A loja escolhida para a loja " + gc + " do GestãoClick não existe ou está inativa."})
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Execuções: ler, cancelar, relatório ----------

const colsExecucao = `id, status, recursos, mapa_lojas, opcoes, progresso, mensagem, cancelar, qtd_erros, criado_por_nome, created_at, atualizado_em, concluido_em`

func lerExecucao(r pgx.Row) (ExecucaoGC, map[string]*ProgressoGC, error) {
	var x ExecucaoGC
	var mapa, opc, prog []byte
	err := r.Scan(&x.ID, &x.Status, &x.Recursos, &mapa, &opc, &prog, &x.Mensagem, &x.Cancelando, &x.QtdErros, &x.CriadoPorNome, &x.CriadoEm, &x.AtualizadoEm, &x.ConcluidoEm)
	if err != nil {
		return x, nil, err
	}
	if err := db.DecodificarJSON(mapa, &x.MapaLojas, "migracao_gc_execucoes.mapa_lojas"); err != nil {
		return x, nil, err
	}
	if err := db.DecodificarJSON(opc, &x.Opcoes, "migracao_gc_execucoes.opcoes"); err != nil {
		return x, nil, err
	}
	pm := map[string]*ProgressoGC{}
	if err := db.DecodificarJSON(prog, &pm, "migracao_gc_execucoes.progresso"); err != nil {
		return x, nil, err
	}
	if x.MapaLojas == nil {
		x.MapaLojas = map[string]uuid.UUID{}
	}
	x.Progresso = []ProgressoGC{}
	for _, d := range recursosEmOrdem(x.Recursos) {
		p := pm[d.Chave]
		if p == nil {
			p = &ProgressoGC{Recurso: d.Chave, Titulo: d.Titulo, Status: "pendente"}
			pm[d.Chave] = p
		}
		p.Titulo = d.Titulo
		x.Progresso = append(x.Progresso, *p)
	}
	x.Erros = []ErroGC{}
	if x.Status == "concluida" || x.Status == "cancelada" || x.Status == "interrompida" {
		x.Cancelando = false
	}
	return x, pm, nil
}

func errosDaExecucao(ctx context.Context, tx pgx.Tx, id uuid.UUID, limite int) ([]ErroGC, error) {
	q := `SELECT recurso, loja_gc, externo_id, ref, campo, mensagem FROM migracao_gc_erros WHERE execucao_id = $1 ORDER BY created_at, id`
	args := []any{id}
	if limite > 0 {
		q += ` LIMIT $2`
		args = append(args, limite)
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ErroGC, error) {
		var e ErroGC
		err := r.Scan(&e.Recurso, &e.LojaGC, &e.ExternoID, &e.Ref, &e.Campo, &e.Mensagem)
		return e, err
	})
	if out == nil {
		out = []ErroGC{}
	}
	return out, err
}

// recuperarExecucoes marca como interrompida a execução «em andamento» que nenhum processo roda mais (reinício da API).
func (s *Service) recuperarExecucoes(ctx context.Context, tx pgx.Tx) error {
	rodando := s.gc.rodando.IDs()
	_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = 'interrompida', atualizado_em = now(),
		mensagem = CASE WHEN tipo = 'previa' THEN 'O servidor reiniciou durante a prévia. Gere a prévia novamente.' WHEN tipo = 'desfazer' THEN 'O servidor reiniciou enquanto a importação era desfeita. Use «Retomar» para continuar de onde parou.' ELSE 'O servidor reiniciou no meio da migração. Use «Retomar» para continuar de onde parou.' END
		WHERE status IN ('pendente','executando') AND atualizado_em < now() - $1::interval AND NOT (id = ANY($2))`, fmt.Sprintf("%d seconds", int(execucaoPerdidaApos.Seconds())), rodando)
	return err
}

func (s *Service) ObterExecucaoGC(ctx context.Context, id uuid.UUID) (ExecucaoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return ExecucaoGC{}, err
	}
	var out ExecucaoGC
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		x, _, err := lerExecucao(tx.QueryRow(ctx, `SELECT `+colsExecucao+` FROM migracao_gc_execucoes WHERE id = $1 AND tipo = 'migracao'`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Migração")
		}
		if err != nil {
			return err
		}
		if x.Erros, err = errosDaExecucao(ctx, tx, id, maxTela); err != nil {
			return err
		}
		out = x
		return nil
	})
	return out, err
}

func (s *Service) ListarExecucoesGC(ctx context.Context) ([]ExecucaoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return nil, err
	}
	out := []ExecucaoGC{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colsExecucao+` FROM migracao_gc_execucoes WHERE tipo = 'migracao' ORDER BY created_at DESC LIMIT 30`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, _, err := lerExecucao(rows)
			if err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// CancelarExecucaoGC pede o cancelamento: a página em andamento termina e a execução para (o que já entrou fica).
func (s *Service) CancelarExecucaoGC(ctx context.Context, id uuid.UUID) (ExecucaoGC, error) {
	if err := s.cancelarExecucao(ctx, id, "migracao"); err != nil {
		return ExecucaoGC{}, err
	}
	return s.ObterExecucaoGC(ctx, id)
}

// cancelarExecucao pede o cancelamento de uma migração ou de um desfazer (tipo).
func (s *Service) cancelarExecucao(ctx context.Context, id uuid.UUID, tipo string) error {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status string
		var pedido bool
		if err := tx.QueryRow(ctx, `SELECT status, cancelar FROM migracao_gc_execucoes WHERE id = $1 AND tipo = $2 FOR UPDATE`, id, tipo).Scan(&status, &pedido); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Migração")
			}
			return err
		}
		// o estado terminal é recusado abaixo e desfaz a linha junto
		// pedir de novo com a tarefa ainda rodando não muda nada
		if !pedido || status == "interrompida" {
			if err := audit.Log(ctx, tx, "migracao_gestaoclick", id, "cancelamento_pedido", nil); err != nil {
				return err
			}
		}
		switch status {
		case "pendente", "executando":
			if s.gc.rodando.Rodando(id) {
				_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET cancelar = true, atualizado_em = now() WHERE id = $1`, id)
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = 'cancelada', cancelar = true, concluido_em = now(), atualizado_em = now() WHERE id = $1`, id)
			return err
		case "interrompida":
			_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = 'cancelada', concluido_em = now(), atualizado_em = now() WHERE id = $1`, id)
			return err
		}
		return apperr.Conflict("Esta migração já terminou.")
	})
}

// RelatorioExecucaoGC é o CSV com todos os erros da execução.
func (s *Service) RelatorioExecucaoGC(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return nil, "", err
	}
	var erros []ErroGC
	var criado time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT created_at FROM migracao_gc_execucoes WHERE id = $1 AND tipo <> 'previa'`, id).Scan(&criado); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Migração")
			}
			return err
		}
		var err error
		erros, err = errosDaExecucao(ctx, tx, id, 0)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	linhas := make([][]string, 0, len(erros))
	for _, e := range erros {
		linhas = append(linhas, []string{tituloDe(e.Recurso), e.LojaGC, e.ExternoID, e.Ref, e.Campo, e.Mensagem})
	}
	b, err := planilha.ToCSV([]string{"Recurso", "Loja no GestãoClick", "Id no GestãoClick", "Identificação", "Campo", "Motivo"}, linhas)
	return b, "erros-migracao-api-gestaoclick-" + criado.Format("2006-01-02-1504") + ".csv", err
}
