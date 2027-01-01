package notificacoes

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	pt "nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/webpush"
)

// Web Push (LX-12). O push é um segundo caminho do mesmo aviso do sino: quem recebe o aviso e deu consentimento, neste aparelho e
// para a categoria dele, também recebe a notificação do navegador. Consentimento explícito: um aparelho nasce sem categoria nenhuma
// ligada (nada sai até a pessoa marcar) e a assinatura some ao sair da conta, ao remover o aparelho ou quando o serviço de push diz
// que expirou. Sem chaves VAPID (NITROUS_VAPID_PUBLIC/PRIVATE) o push inteiro fica desligado e o resto segue como sempre.

const (
	maxAparelhos   = 10  // por pessoa
	maxPushTexto   = 140 // o resto fica no sino
	envioParalelos = 8
	tempoEnvio     = 10 * time.Second
)

// PushCategoria é uma categoria de aviso que a pessoa pode ligar por aparelho.
type PushCategoria struct {
	Chave string `json:"chave"`
	Nome  string `json:"nome"`
}

var nomesCategoria = map[string]string{
	CatFiscal: "Fiscal", CatEstoque: "Estoque", CatFinanceiro: "Financeiro", CatCompras: "Compras e aprovações", CatVendas: "Vendas",
	CatSistema: "Sistema e agentes de IA", CatAgenda: "Agenda", CatComunicados: "Comunicados",
}

// PushAparelho é um aparelho com consentimento.
type PushAparelho struct {
	ID            uuid.UUID  `json:"id"`
	Endpoint      string     `json:"endpoint"`
	Rotulo        string     `json:"rotulo" doc:"Navegador e sistema, para a pessoa reconhecer o aparelho"`
	Categorias    []string   `json:"categorias" doc:"Categorias que este aparelho aceitou receber"`
	CriadoEm      time.Time  `json:"criado_em"`
	UltimoEnvioEm *time.Time `json:"ultimo_envio_em,omitempty"`
}

// PushEstado é o que a tela de preferências precisa: se o push existe, a chave para assinar, o que dá para ligar e os aparelhos.
type PushEstado struct {
	Ativo        bool            `json:"ativo" doc:"Falso quando o servidor não tem as chaves VAPID: nenhum push é enviado"`
	ChavePublica string          `json:"chave_publica,omitempty" doc:"Chave VAPID (base64url) para PushManager.subscribe"`
	Categorias   []PushCategoria `json:"categorias" doc:"As categorias de aviso a que o usuário tem acesso, para ativar por aparelho"`
	Aparelhos    []PushAparelho  `json:"aparelhos"`
}

// PushAssinarIn é a assinatura que o navegador entrega (PushSubscription.toJSON) mais a escolha da pessoa.
type PushAssinarIn struct {
	Endpoint   string   `json:"endpoint" minLength:"10" maxLength:"2000"`
	P256dh     string   `json:"p256dh" minLength:"10" maxLength:"200"`
	Auth       string   `json:"auth" minLength:"8" maxLength:"100"`
	Rotulo     string   `json:"rotulo,omitempty" maxLength:"120"`
	Categorias []string `json:"categorias" maxItems:"20" doc:"As categorias aceitas neste aparelho. Vazio: o aparelho fica cadastrado, mas nada é enviado"`
}

func (s *Service) pushAtivo() bool { return s.push != nil && s.push.ChavePublica() != "" }

// categoriasDe são as categorias a que o principal tem acesso (as dos tipos de aviso que ele vê).
func categoriasDe(visiveis []string) []PushCategoria {
	vistas := map[string]bool{}
	out := []PushCategoria{}
	for _, chave := range visiveis {
		a, ok := aviso(chave)
		if !ok || vistas[a.Categoria] {
			continue
		}
		vistas[a.Categoria] = true
		out = append(out, PushCategoria{a.Categoria, nomesCategoria[a.Categoria]})
	}
	slices.SortFunc(out, func(x, y PushCategoria) int { return strings.Compare(x.Nome, y.Nome) })
	return out
}

// Push devolve o estado do push da pessoa logada.
func (s *Service) Push(ctx context.Context) (PushEstado, error) {
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return PushEstado{}, err
	}
	out := PushEstado{Ativo: s.pushAtivo(), Categorias: categoriasDe(visiveis(p)), Aparelhos: []PushAparelho{}}
	if out.Ativo {
		out.ChavePublica = s.push.ChavePublica()
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, endpoint, rotulo, categorias, criado_em, ultimo_envio_em FROM push_assinaturas WHERE user_id = $1 ORDER BY criado_em`, dono)
		if err != nil {
			return err
		}
		out.Aparelhos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PushAparelho])
		return err
	})
	if out.Aparelhos == nil {
		out.Aparelhos = []PushAparelho{}
	}
	return out, err
}

// AssinarPush cadastra (ou atualiza) o aparelho da pessoa com as categorias que ela aceitou. A mesma assinatura em outra pessoa da
// empresa (aparelho compartilhado) passa para quem está logado agora.
func (s *Service) AssinarPush(ctx context.Context, in PushAssinarIn) (PushAparelho, error) {
	if err := sessaoDaPessoa(ctx); err != nil {
		return PushAparelho{}, err
	}
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return PushAparelho{}, err
	}
	if !s.pushAtivo() {
		return PushAparelho{}, apperr.InvalidMsg("O push não está ativado neste servidor.")
	}
	if retry, ok := s.limPush.Permitir(dono.String()); !ok {
		return PushAparelho{}, apperr.TooManyRequests("Muitas alterações de push em pouco tempo. Tente novamente em instantes.", retry)
	}
	if err := webpush.ValidarChaves(in.P256dh, in.Auth); err != nil {
		return PushAparelho{}, apperr.Invalid(map[string]string{"p256dh": "Chaves do aparelho inválidas."})
	}
	if err := s.push.ValidarEndpoint(ctx, in.Endpoint); err != nil {
		return PushAparelho{}, apperr.Invalid(map[string]string{"endpoint": "Endereço de push recusado: " + err.Error() + "."})
	}
	permitidas := categoriasDe(visiveis(p))
	cats := []string{}
	for _, c := range in.Categorias {
		if !slices.ContainsFunc(permitidas, func(x PushCategoria) bool { return x.Chave == c }) {
			return PushAparelho{}, apperr.Invalid(map[string]string{"categorias": "Categoria que você não tem acesso: " + c})
		}
		if !slices.Contains(cats, c) {
			cats = append(cats, c)
		}
	}
	var out PushAparelho
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM push_assinaturas WHERE user_id = $1 AND endpoint <> $2`, dono, in.Endpoint).Scan(&n); err != nil {
			return err
		}
		if n >= maxAparelhos {
			return apperr.InvalidMsg("Você já tem 10 aparelhos com push. Remova um para ativar este.")
		}
		// a tela regrava o aparelho a cada troca de categorias: só o aparelho novo é «ativado»
		var antesCats []string
		var antesRotulo string
		var antesDono uuid.UUID
		errAntes := tx.QueryRow(ctx, `SELECT categorias, rotulo, user_id FROM push_assinaturas WHERE endpoint = $1 FOR UPDATE`, in.Endpoint).Scan(&antesCats, &antesRotulo, &antesDono)
		if errAntes != nil && !errors.Is(errAntes, pgx.ErrNoRows) {
			return errAntes
		}
		if err := tx.QueryRow(ctx, `INSERT INTO push_assinaturas (id, tenant_id, user_id, endpoint, p256dh, auth, categorias, rotulo)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)
			ON CONFLICT (tenant_id, endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, categorias = EXCLUDED.categorias, rotulo = EXCLUDED.rotulo
			RETURNING id, endpoint, rotulo, categorias, criado_em, ultimo_envio_em`,
			uuid.Must(uuid.NewV7()), dono, in.Endpoint, in.P256dh, in.Auth, cats, strings.TrimSpace(in.Rotulo)).
			Scan(&out.ID, &out.Endpoint, &out.Rotulo, &out.Categorias, &out.CriadoEm, &out.UltimoEnvioEm); err != nil {
			return err
		}
		// só o id do aparelho: nem o endereço de push, nem as chaves, nem o nome que a pessoa deu
		acao := "ativado"
		if errAntes == nil && antesDono == dono {
			if antesRotulo == out.Rotulo && slices.Equal(slices.Sorted(slices.Values(antesCats)), slices.Sorted(slices.Values(out.Categorias))) {
				return nil
			}
			acao = "alterado"
		}
		return audit.Log(ctx, tx, "push_aparelho", out.ID, acao, nil)
	})
	return out, err
}

// CancelarPush remove um aparelho da pessoa, por id (tela de preferências) ou por endereço (ao sair da conta). Idempotente.
func (s *Service) CancelarPush(ctx context.Context, id uuid.UUID, endpoint string) error {
	if err := sessaoDaPessoa(ctx); err != nil {
		return err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var removido uuid.UUID
		err := tx.QueryRow(ctx, `DELETE FROM push_assinaturas WHERE user_id = $1 AND (id = $2 OR (endpoint = $3 AND $3 <> '')) RETURNING id`, dono, id, endpoint).Scan(&removido)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "push_aparelho", removido, "removido", nil)
	})
}

// Empurrao é a notificação do navegador.
type Empurrao struct {
	Categoria string
	Titulo    string
	Texto     string
	Link      string
	Tag       string // o mesmo tag troca a notificação em vez de empilhar
	Urgencia  string // «normal» (padrão) ou «low» (avisos só informativos: o aparelho dormindo não acorda)
}

type pushAlvo struct {
	id                     uuid.UUID
	endpoint, p256dh, auth string
}

// Empurrar manda o push às pessoas, só nos aparelhos que aceitaram a categoria. Chamar depois de gravar o aviso do sino; nunca
// devolve erro (falha de push não desfaz o aviso) e não faz nada com o push desligado. O contexto leva a empresa.
func (s *Service) Empurrar(ctx context.Context, pessoas []uuid.UUID, e Empurrao) {
	s.empurrar(ctx, pessoas, e)
}

// EmpurrarPara informa se algum aparelho aceitou a mensagem, para permitir outro canal em caso de falha.
func (s *Service) EmpurrarPara(ctx context.Context, pessoa uuid.UUID, e Empurrao) bool {
	return s.empurrar(ctx, []uuid.UUID{pessoa}, e)
}

func (s *Service) empurrar(ctx context.Context, pessoas []uuid.UUID, e Empurrao) bool {
	if !s.pushAtivo() || len(pessoas) == 0 {
		return false
	}
	var alvos []pushAlvo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, endpoint, p256dh, auth FROM push_assinaturas WHERE user_id = ANY($1) AND $2 = ANY(categorias)`, pessoas, e.Categoria)
		if err != nil {
			return err
		}
		alvos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (pushAlvo, error) {
			var a pushAlvo
			return a, r.Scan(&a.id, &a.endpoint, &a.p256dh, &a.auth)
		})
		return err
	})
	if err != nil || len(alvos) == 0 {
		if err != nil {
			slog.WarnContext(ctx, "push: não foi possível ler os aparelhos", "err", err)
		}
		return false
	}
	texto := []rune(e.Texto)
	if len(texto) > maxPushTexto {
		texto = append(texto[:maxPushTexto-1], '…')
	}
	carga, _ := json.Marshal(map[string]string{"titulo": pt.Reticencias(e.Titulo, 100), "texto": string(texto), "link": e.Link, "tag": e.Tag, "categoria": e.Categoria})
	var mu sync.Mutex
	var feitos, expirados []uuid.UUID
	var wg sync.WaitGroup
	vaga := make(chan struct{}, envioParalelos)
	for _, a := range alvos {
		wg.Add(1)
		vaga <- struct{}{}
		jobs.Go(ctx, "notificações: push", func() {
			defer func() { <-vaga; wg.Done() }()
			c, cancel := context.WithTimeout(ctx, tempoEnvio)
			defer cancel()
			err := s.push.Enviar(c, webpush.Assinatura{Endpoint: a.endpoint, P256dh: a.p256dh, Auth: a.auth}, carga, e.Urgencia)
			mu.Lock()
			defer mu.Unlock()
			switch err {
			case nil:
				feitos = append(feitos, a.id)
			case webpush.ErrExpirada:
				expirados = append(expirados, a.id)
			default:
				slog.WarnContext(c, "push: envio falhou", "err", err)
			}
		})
	}
	wg.Wait()
	if len(feitos)+len(expirados) == 0 {
		return false
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM push_assinaturas WHERE id = ANY($1)`, expirados); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE push_assinaturas SET ultimo_envio_em = now() WHERE id = ANY($1)`, feitos)
		return err
	}); err != nil {
		slog.WarnContext(ctx, "push: não foi possível atualizar os aparelhos", "err", err)
	}
	return len(feitos) > 0
}
