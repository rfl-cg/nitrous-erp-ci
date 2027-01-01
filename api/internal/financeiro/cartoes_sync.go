package financeiro

import (
	"context"
	"errors"
	"log/slog"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/texto"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/stone"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/observ"
)

// Busca automática pela API da adquirente (Central de integrações) — CON-01. Hoje só a Stone; a próxima adquirente com API entra
// como mais um conector em ConfigCartoes.Conectores. O arquivo vai ao mesmo importador do upload (idempotente por conteúdo).

// ConectorCartao é o que o Financeiro precisa de um conector de adquirente: baixar o arquivo do dia.
type ConectorCartao interface {
	ID() string
	Baixar(ctx context.Context, cred integracoes.Credenciais, dia time.Time) ([]byte, error)
}

var _ ConectorCartao = (*stone.Conector)(nil)

// ConfigCartoes liga a Central de integrações à conciliação de cartões (nil = só importação por arquivo).
type ConfigCartoes struct {
	Integracoes *integracoes.Service
	Conectores  []ConectorCartao
}

type cartoesIntegracao struct{ ConfigCartoes }

func (c *cartoesIntegracao) conectorDe(id string) ConectorCartao {
	for _, x := range c.Conectores {
		if x.ID() == id {
			return x
		}
	}
	return nil
}

// ComCartoes liga a busca pela API das adquirentes.
func (s *Service) ComCartoes(c ConfigCartoes) *Service {
	if c.Integracoes == nil || len(c.Conectores) == 0 {
		return s
	}
	s.cartoes = &cartoesIntegracao{c}
	return s
}

func sistemaCartao(tenant uuid.UUID, adq string) authctx.Principal {
	return authctx.Principal{TenantID: tenant, Nome: texto.Capitalizar(adq) + " (integração)", Tipo: "sistema", Canal: "agendador", TodasLojas: true}
}

type SincronizarAdquirenteInput struct {
	LojaID *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	Dias   int        `json:"dias,omitempty" required:"false" minimum:"1" maximum:"31" doc:"Quantidade de dias anteriores consultados na primeira sincronização (padrão 7). Depois, continua do último dia importado"`
}

type SincronizacaoAdquirente struct {
	Dias        int    `json:"dias" doc:"Dias buscados nesta rodada"`
	Arquivos    int    `json:"arquivos" doc:"Arquivos novos importados"`
	Repetidos   int    `json:"repetidos" doc:"Dias cujo arquivo já tinha sido importado"`
	Novas       int    `json:"novas"`
	Atualizadas int    `json:"atualizadas"`
	Pagamentos  int    `json:"pagamentos"`
	Ate         string `json:"ate" doc:"Último dia importado"`
	Mensagem    string `json:"mensagem"`
}

// SincronizarCartao busca na API da adquirente os arquivos dos dias que faltam (até ontem: o arquivo do dia só sai depois das 5h do dia
// seguinte) e os importa. Exige importar extrato e a conexão da adquirente conectada na Central.
func (s *Service) SincronizarCartao(ctx context.Context, adq string, in SincronizarAdquirenteInput) (SincronizacaoAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return SincronizacaoAdquirente{}, err
	}
	if _, err := adquirenteDe(adq); err != nil {
		return SincronizacaoAdquirente{}, err
	}
	return s.sincronizarCartao(ctx, adq, in.LojaID, in.Dias)
}

func (s *Service) sincronizarCartao(ctx context.Context, adq string, lojaID *uuid.UUID, dias int) (SincronizacaoAdquirente, error) {
	var out SincronizacaoAdquirente
	if s.cartoes == nil || s.cartoes.conectorDe(adq) == nil {
		return out, apperr.Conflict("A busca automática não está disponível para esta adquirente. Importe o arquivo de conciliação.")
	}
	ad, _ := adquirentes.Obter(adq)
	var loja uuid.UUID
	var cfg cfgCartao
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		if loja, e = lojaCartao(ctx, tx, lojaID); e != nil {
			return e
		}
		cfg, e = lerCfg(ctx, tx, adq, loja)
		return e
	}); err != nil {
		return out, err
	}
	if cfg.Codigo == "" {
		return out, apperr.Conflict("Informe o StoneCode desta loja em «Configurar» para buscar pela API: cada loja só recebe o arquivo do seu próprio código.")
	}
	cs, err := s.cartoes.Integracoes.ConexoesAtivas(ctx, adq)
	if err != nil {
		return out, err
	}
	var con *integracoes.ConexaoInfo
	for i := range cs {
		if (cs[i].Estado == "conectada" || cs[i].Estado == "erro") && cs[i].ExtContaID == cfg.Codigo {
			con = &cs[i]
			break
		}
	}
	if con == nil {
		return out, apperr.Conflict("Nenhuma conexão da " + texto.Capitalizar(adq) + " tem o StoneCode " + cfg.Codigo + ". Conecte em Configurações › Integrações › " + texto.Capitalizar(adq) + " com a chave e o StoneCode desta loja.")
	}
	t, err := s.cartoes.Integracoes.Token(ctx, con.ID)
	if err != nil {
		if errors.Is(err, integracoes.ErrReconectar) {
			return out, apperr.Conflict("A conexão venceu: reconecte em Configurações › Integrações › " + texto.Capitalizar(adq) + ".")
		}
		return out, err
	}
	ontem := br.HojeData().AddDate(0, 0, -1)
	if dias <= 0 {
		dias = 7
	}
	ini := ontem.AddDate(0, 0, -(min(dias, 31) - 1))
	if cfg.SyncAte != nil && cfg.SyncAte.AddDate(0, 0, 1).After(ini) {
		ini = cfg.SyncAte.AddDate(0, 0, 1)
	}
	if ini.After(ontem) {
		out.Mensagem = "Todos os arquivos disponíveis já foram importados: o arquivo de hoje só fica disponível depois das 5h de amanhã."
		out.Ate = dataStr(ontem)
		return out, nil
	}
	conector := s.cartoes.conectorDe(adq)
	ultimo := time.Time{}
	for d := ini; !d.After(ontem); d = d.AddDate(0, 0, 1) {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		b, err := conector.Baixar(ctx, t.Credenciais, d)
		if err != nil {
			msg := strings.TrimRight(texto.Capitalizar(err.Error()), ".") + "."
			var temp interface{ Temporario() bool }
			if errors.As(err, &temp) && temp.Temporario() {
				s.cartoes.Integracoes.RegistrarEvento(ctx, &con.ID, adq, "sync", "falhou", msg, d.Format("20060102"))
			} else {
				s.cartoes.Integracoes.MarcarErro(ctx, con.ID, "erro", msg)
				s.cartoes.Integracoes.RegistrarEvento(ctx, &con.ID, adq, "sync", "falhou", msg, d.Format("20060102"))
			}
			if out.Arquivos+out.Repetidos > 0 {
				break // o que já entrou fica; a próxima rodada continua deste dia
			}
			return out, apperr.Conflict(msg)
		}
		r, err := s.importarCartao(ctx, ad, adq+"-"+d.Format("20060102")+".xml", "api", b, &loja)
		if err != nil {
			s.cartoes.Integracoes.RegistrarEvento(ctx, &con.ID, adq, "sync", "falhou", "Não foi possível importar o arquivo de "+br.DataBRDe(d)+": "+motivoDe(err), d.Format("20060102"))
			return out, err
		}
		out.Dias++
		if r.Repetido {
			out.Repetidos++
		} else {
			out.Arquivos++
			out.Novas += r.Novas
			out.Atualizadas += r.Atualizadas
			out.Pagamentos += r.Pagamentos
		}
		ultimo = d
	}
	if !ultimo.IsZero() {
		out.Ate = dataStr(ultimo)
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `INSERT INTO cartao_config (loja_id, adquirente, sync_ate) VALUES ($1, $2, $3)
				ON CONFLICT (tenant_id, loja_id, adquirente) DO UPDATE SET sync_ate = greatest(coalesce(cartao_config.sync_ate, EXCLUDED.sync_ate), EXCLUDED.sync_ate), updated_at = now()`, loja, adq, ultimo)
			return e
		}); err != nil {
			return out, err
		}
		s.cartoes.Integracoes.MarcarSync(ctx, con.ID)
		s.cartoes.Integracoes.RegistrarEvento(ctx, &con.ID, adq, "sync", "ok", eventoSincronizacaoCartoes(out, br.DataBRDe(ultimo)), "")
	}
	out.Mensagem = mensagemSincronizacaoCartoes(out)
	return out, nil
}

// eventoSincronizacaoCartoes é a linha do histórico da conexão; ate é o último dia trazido, já em dd/mm/aaaa.
func eventoSincronizacaoCartoes(out SincronizacaoAdquirente, ate string) string {
	return texto.Plural(out.Arquivos, "arquivo novo", "arquivos novos") + " até " + ate + ": " +
		texto.Plural(out.Novas, "venda nova", "vendas novas") + ", " + texto.Plural(out.Pagamentos, "repasse", "repasses")
}

// mensagemSincronizacaoCartoes é o resumo que a tela mostra depois da busca.
func mensagemSincronizacaoCartoes(out SincronizacaoAdquirente) string {
	return texto.Plural(out.Dias, "dia conferido", "dias conferidos") + ": " +
		texto.Plural(out.Arquivos, "arquivo novo", "arquivos novos") + ", " + texto.Plural(out.Repetidos, "já importado", "já importados") + "; " +
		texto.Plural(out.Novas, "venda nova", "vendas novas") + " e " + texto.Plural(out.Pagamentos, "repasse", "repasses") + "."
}

// ---------- Rotina de fundo ----------

const cartoesIntervalo = time.Hour

// IniciarCartoes liga a busca diária das adquirentes conectadas: depois das 5h, traz o arquivo do dia anterior de cada loja já configurada.
func (s *Service) IniciarCartoes(ctx context.Context) <-chan struct{} {
	if s.cartoes == nil {
		pronto := make(chan struct{})
		close(pronto)
		return pronto
	}
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "cartões: rodada", Monitor: observ.MonitorIntervalo("cartoes", cartoesIntervalo, 3, 6), AtrasoInicial: 3 * time.Minute, Intervalo: cartoesIntervalo}, s.RodarCartoes)
}

// RodarCartoes faz uma rodada em todas as empresas com conexão da Stone.
func (s *Service) RodarCartoes(ctx context.Context) error {
	if s.cartoes == nil {
		return nil
	}
	empresas, err := s.cartoes.Integracoes.EmpresasStone(ctx)
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.RodarCartoesEmpresa(authctx.With(ctx, sistemaCartao(id, stone.ID)), stone.ID); err != nil && primeiro == nil {
			slog.ErrorContext(ctx, "cartões: empresa", "tenant", id, "err", err)
			primeiro = err
		}
	}
	return primeiro
}

// RodarCartoesEmpresa busca o que falta de cada loja configurada da empresa do contexto (testes e rotina). Antes das 5h (Brasília) não
// faz nada: o arquivo de ontem ainda não saiu.
func (s *Service) RodarCartoesEmpresa(ctx context.Context, adq string) error {
	agora := time.Now().In(br.Local())
	if agora.Hour() < 5 {
		return nil
	}
	var lojas []uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT loja_id FROM cartao_config WHERE adquirente = $1 AND codigo <> '' AND (sync_ate IS NULL OR sync_ate < $2::date - 1) ORDER BY loja_id`, adq, br.HojeData())
		if err != nil {
			return err
		}
		lojas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, l := range lojas {
		l := l
		if _, err := s.sincronizarCartao(ctx, adq, &l, 0); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}
