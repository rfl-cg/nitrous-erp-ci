package plataforma

// ---------- Alertas e canais de aviso (REG-07 e CD-43) ----------
// O dono escolhe o que gera alerta e por onde é avisado. O e-mail continua o do resumo.go, sem mudança. Os canais novos
// (notificação no telefone e WhatsApp) nascem desligados: sem ligar, nada sai. Nenhum texto leva dado de cliente das empresas.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/webpush"
	"nitrous/api/internal/seguranca"
)

// Limiares das detecções. É o único lugar: a tela descreve cada item a partir daqui (descricaoDoItem).
const (
	erroRepetidoQtd   = 10 // mesma área e ação
	erroRepetidoMin   = 15
	erroPicoQtd       = 20 // erros na última hora...
	erroPicoVezes     = 3  // ...e acima de tantas vezes a média por hora das 24 anteriores
	exclusaoQtd       = 50
	exclusaoMin       = 10
	acessoQtd         = 10
	acessoMin         = 15
	integracaoHoras   = 6
	ideiaHora         = 9 // segunda-feira, horário de Brasília
	silencioDe        = 22
	silencioAte       = 7
	maxAparelhos      = 10
	alertasRecentes   = 20
	chaveConfigCanais = "alertas_canais"
)

const (
	itemBackup      = "backup"
	itemErroNovo    = "erro_novo"
	itemRepetidos   = "erros_repetidos"
	itemExclusao    = "exclusao"
	itemAcesso      = "acesso"
	itemIntegracao  = "integracao"
	itemTarefa      = "tarefa"
	itemIdeia       = "ideia"
	itemCobranca    = "cobranca"
	canalPush       = "push"
	canalWhatsApp   = "whatsapp"
	prefixoEspelhos = "espelho:" // cópia de um alerta do resumo.go, só para os canais novos
)

type itemCatalogo struct {
	codigo, nome, descricao string
	ativo, grave            bool // o padrão
}

// catalogoAlertas é o que existe de fato: a tela não mostra item que o servidor não detecta.
var catalogoAlertas = []itemCatalogo{
	{itemBackup, "Backup não concluído", "Backup agendado do banco ausente ou com mais de 36 horas, ou cópia fora do servidor atrasada. Cópias anteriores a uma atualização ou sob demanda não contam como agendadas.", true, true},
	{itemErroNovo, "Erro novo em produção", "Problema novo ou reaberto registrado no Sentry.", true, false},
	{itemRepetidos, "Erros repetidos ou em aumento", fmt.Sprintf("%d erros da mesma ação em %d minutos, ou pelo menos %d erros na última hora e mais de %d vezes a média das 24 horas anteriores.", erroRepetidoQtd, erroRepetidoMin, erroPicoQtd, erroPicoVezes), true, false},
	{itemExclusao, "Exclusão em grande quantidade", fmt.Sprintf("%d exclusões ou mais pela mesma pessoa, na mesma empresa, em %d minutos.", exclusaoQtd, exclusaoMin), true, true},
	{itemAcesso, "Acesso fora do padrão", fmt.Sprintf("%d acessos recusados ou mais da mesma pessoa em %d minutos.", acessoQtd, acessoMin), true, false},
	{itemIntegracao, "Integração parada", fmt.Sprintf("Integração de uma empresa somente com falhas há %d horas.", integracaoHoras), true, false},
	{itemTarefa, "Tarefa não executada", "Rotina agendada do servidor ou coleta de métricas sem execução no prazo previsto, inclusive a que nunca executou. Não inclui o recebimento de mensagens do Telegram, que não tem horário.", true, false},
	{itemIdeia, "Nova ideia recebida", fmt.Sprintf("Um aviso por semana, às segundas-feiras a partir das %d h, com as ideias registradas nos sete dias anteriores.", ideiaHora), false, false},
}

// itemDaCobranca (SAAS-06) só aparece com a cobrança das mensalidades ligada.
var itemDaCobranca = itemCatalogo{itemCobranca, "Cobrança das mensalidades", "Fatura contestada, divergência com o Asaas, fatura sem envio há mais de uma hora ou aviso do Asaas com erro.", true, true}

func (s *Service) catalogo() []itemCatalogo {
	if s.mensalidades.Ligada() {
		return append(slices.Clip(catalogoAlertas), itemDaCobranca)
	}
	return catalogoAlertas
}

func doCatalogo(codigo string) (itemCatalogo, bool) {
	if codigo == itemCobranca {
		return itemDaCobranca, true
	}
	for _, i := range catalogoAlertas {
		if i.codigo == codigo {
			return i, true
		}
	}
	return itemCatalogo{}, false
}

type preferenciaGravada struct {
	Ativo bool `json:"ativo"`
	Grave bool `json:"grave"`
}

// canaisGravados é o valor de plataforma_config «alertas_canais».
type canaisGravados struct {
	Versao   int                           `json:"versao"`
	Push     bool                          `json:"push"`
	WhatsApp bool                          `json:"whatsapp"`
	Silencio bool                          `json:"silencio"`
	Itens    map[string]preferenciaGravada `json:"itens,omitempty"`
}

func (c canaisGravados) item(codigo string) preferenciaGravada {
	if p, ok := c.Itens[codigo]; ok {
		return p
	}
	i, _ := doCatalogo(codigo)
	return preferenciaGravada{Ativo: i.ativo, Grave: i.grave}
}

func lerCanais(ctx context.Context, tx pgx.Tx, travar bool) (canaisGravados, error) {
	c := canaisGravados{Versao: 1, Silencio: true}
	q := `SELECT valor FROM plataforma_config WHERE chave = $1`
	if travar {
		q += ` FOR UPDATE` // x:ok sql: sufixo constante
	}
	var v string
	if err := tx.QueryRow(ctx, q, chaveConfigCanais).Scan(&v); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return c, err
	}
	if v != "" {
		if err := json.Unmarshal([]byte(v), &c); err != nil {
			return canaisGravados{Versao: 1, Silencio: true}, err
		}
	}
	return c, nil
}

// TelefonesDosDonos dá os celulares já confirmados de quem é dono da plataforma; o iam.Service cumpre.
type TelefonesDosDonos interface {
	CelularesDosDonos(ctx context.Context) ([]string, error)
}

// ComAlertas liga o enviador de notificação (nil = não configurado) e a busca dos celulares dos donos.
func (s *Service) ComAlertas(push webpush.Enviador, fones TelefonesDosDonos) *Service {
	s.push, s.fones = push, fones
	return s
}

type ItemDeAlerta struct {
	Codigo    string `json:"codigo"`
	Nome      string `json:"nome"`
	Descricao string `json:"descricao"`
	Ativo     bool   `json:"ativo"`
	Grave     bool   `json:"grave" doc:"Avisa mesmo no horário de silêncio; no WhatsApp, só os graves são enviados"`
}

type CanalDeAlerta struct {
	Ligado     bool   `json:"ligado"`
	Disponivel bool   `json:"disponivel"`
	Motivo     string `json:"motivo,omitempty" doc:"Por que o canal está indisponível"`
}

type AparelhoDeAlerta struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	Identificador string    `json:"identificador" doc:"SHA-256 do endereço de notificação, para o aparelho se reconhecer"`
	CriadoEm      time.Time `json:"criado_em"`
}

type AlertaRecente struct {
	Nivel       string     `json:"nivel"`
	Titulo      string     `json:"titulo"`
	Detalhe     string     `json:"detalhe,omitempty"`
	Quando      time.Time  `json:"quando"`
	ResolvidoEm *time.Time `json:"resolvido_em,omitempty"`
	Destino     string     `json:"destino,omitempty" doc:"Endereço da tela do console que mostra o caso"`
	IssueURL    string     `json:"issue_url,omitempty"`
}

type EmailDeAlerta struct {
	Configurado bool `json:"configurado" doc:"O servidor envia e-mail"`
	Alertas     bool `json:"alertas"`
	ResumoAtivo bool `json:"resumo_ativo"`
	ResumoHora  int  `json:"resumo_hora"`
}

type AlertasPlataforma struct {
	Versao      int                `json:"versao"`
	Itens       []ItemDeAlerta     `json:"itens"`
	Push        CanalDeAlerta      `json:"push"`
	WhatsApp    CanalDeAlerta      `json:"whatsapp"`
	Silencio    bool               `json:"silencio"`
	SilencioDe  int                `json:"silencio_de"`
	SilencioAte int                `json:"silencio_ate"`
	Email       EmailDeAlerta      `json:"email"`
	ChavePush   string             `json:"chave_push,omitempty" doc:"Chave pública VAPID usada para registrar o aparelho"`
	Aparelhos   []AparelhoDeAlerta `json:"aparelhos"`
	Recentes    []AlertaRecente    `json:"recentes"`
}

type PreferenciaDeItemDeAlerta struct {
	Codigo string `json:"codigo" enum:"backup,erro_novo,erros_repetidos,exclusao,acesso,integracao,tarefa,ideia"`
	Ativo  bool   `json:"ativo"`
	Grave  bool   `json:"grave"`
}

type AlertasEntrada struct {
	Versao   int                         `json:"versao" minimum:"1"`
	Push     bool                        `json:"push"`
	WhatsApp bool                        `json:"whatsapp"`
	Silencio bool                        `json:"silencio"`
	Itens    []PreferenciaDeItemDeAlerta `json:"itens" maxItems:"20"`
	Motivo   string                      `json:"motivo" minLength:"10" maxLength:"300"`
}

type AparelhoDeAlertaEntrada struct {
	Endpoint string `json:"endpoint" minLength:"10" maxLength:"2000"`
	P256dh   string `json:"p256dh" maxLength:"200"`
	Auth     string `json:"auth" maxLength:"100"`
	Motivo   string `json:"motivo" minLength:"10" maxLength:"300"`
}

type MotivoDeAlertaEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type ResultadoDeTesteDeAlerta struct {
	Canal    string `json:"canal" enum:"push,whatsapp"`
	Enviado  bool   `json:"enviado"`
	Mensagem string `json:"mensagem"`
}

type TesteDeAlerta struct {
	Canais []ResultadoDeTesteDeAlerta `json:"canais"`
}

const celularNaoConfirmado = "Nenhum celular confirmado na sua conta. Confirme o celular no ERP, em Minha conta."

// disponibilidade diz se cada canal novo pode funcionar neste servidor, com o motivo quando não pode.
func (s *Service) disponibilidade(ctx context.Context) (push, wa CanalDeAlerta, err error) {
	push = CanalDeAlerta{Disponivel: s.push != nil && s.push.ChavePublica() != ""}
	if !push.Disponivel {
		push.Motivo = "As notificações no telefone não estão configuradas neste servidor."
	}
	wa = CanalDeAlerta{Motivo: "O WhatsApp da plataforma não está configurado neste servidor."}
	if s.provWA != nil && s.fones != nil {
		n, err := s.fones.CelularesDosDonos(ctx)
		if err != nil {
			return push, wa, err
		}
		if len(n) == 0 {
			wa.Motivo = celularNaoConfirmado
		} else {
			wa.Disponivel, wa.Motivo = true, ""
		}
	}
	return push, wa, nil
}

// Alertas é o que a tela «Alertas e resumo diário» mostra além do resumo.
func (s *Service) Alertas(ctx context.Context) (AlertasPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	out, err := s.estadoDosAlertas(ctx, d)
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "alertas")
	return out, nil
}

func (s *Service) estadoDosAlertas(ctx context.Context, d Dono) (AlertasPlataforma, error) {
	out := AlertasPlataforma{Itens: []ItemDeAlerta{}, Aparelhos: []AparelhoDeAlerta{}, Recentes: []AlertaRecente{}, SilencioDe: silencioDe, SilencioAte: silencioAte}
	push, wa, err := s.disponibilidade(ctx)
	if err != nil {
		return out, err
	}
	if push.Disponivel {
		out.ChavePush = s.push.ChavePublica()
	}
	var recentes []recenteBruto
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		c, err := lerCanais(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Versao, out.Silencio = c.Versao, c.Silencio
		push.Ligado, wa.Ligado = c.Push, c.WhatsApp
		for _, i := range s.catalogo() {
			p := c.item(i.codigo)
			out.Itens = append(out.Itens, ItemDeAlerta{Codigo: i.codigo, Nome: i.nome, Descricao: i.descricao, Ativo: p.Ativo, Grave: p.Grave})
		}
		res, _, err := s.configResumo(ctx, tx)
		if err != nil {
			return err
		}
		out.Email = EmailDeAlerta{Configurado: s.emailAtivo(), Alertas: res.Alertas, ResumoAtivo: res.Ativo, ResumoHora: res.Hora}
		rows, err := tx.Query(ctx, `SELECT id, nome, endpoint, criado_em FROM plataforma_push_aparelhos WHERE user_id = $1 ORDER BY criado_em, id`, d.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a AparelhoDeAlerta
			var endpoint string
			if err := rows.Scan(&a.ID, &a.Nome, &endpoint, &a.CriadoEm); err != nil {
				return err
			}
			a.Identificador = token.HashHex(endpoint)
			out.Aparelhos = append(out.Aparelhos, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		recentes, err = lerRecentes(ctx, tx)
		return err
	})
	if err != nil {
		return out, err
	}
	out.Push, out.WhatsApp = push, wa
	out.Recentes, err = s.comDestinos(ctx, recentes)
	return out, err
}

// SalvarAlertas grava os itens e os canais. Só recusa ligar um canal indisponível: desligar sempre é possível.
func (s *Service) SalvarAlertas(ctx context.Context, in AlertasEntrada) (AlertasPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	for _, i := range in.Itens { //ordem:ok in.Itens é a lista recebida, não um mapa
		if _, ok := doCatalogo(i.Codigo); !ok {
			return AlertasPlataforma{}, apperr.Invalid(map[string]string{"itens": "Escolha um item da lista."})
		}
	}
	push, wa, err := s.disponibilidade(ctx)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := lerCanais(ctx, tx, true)
		if err != nil {
			return err
		}
		if in.Versao != antes.Versao {
			return apperr.ConflictCode(edicao.CodigoVersaoDesatualizada, "Os alertas foram alterados em outra janela. Recarregue a página para ver a versão atual.")
		}
		if in.Push && !antes.Push && !push.Disponivel {
			return apperr.Invalid(map[string]string{"push": push.Motivo})
		}
		if in.WhatsApp && !antes.WhatsApp && !wa.Disponivel {
			return apperr.Invalid(map[string]string{"whatsapp": wa.Motivo})
		}
		depois := canaisGravados{Versao: antes.Versao, Push: in.Push, WhatsApp: in.WhatsApp, Silencio: in.Silencio, Itens: map[string]preferenciaGravada{}}
		mudou := in.Push != antes.Push || in.WhatsApp != antes.WhatsApp || in.Silencio != antes.Silencio
		for _, i := range s.catalogo() {
			depois.Itens[i.codigo] = antes.item(i.codigo)
		}
		for _, i := range in.Itens {
			depois.Itens[i.Codigo] = preferenciaGravada{Ativo: i.Ativo, Grave: i.Grave}
		}
		for _, i := range s.catalogo() {
			mudou = mudou || depois.Itens[i.codigo] != antes.item(i.codigo)
		}
		if !mudou {
			return nil
		}
		depois.Versao++
		b, err := json.Marshal(depois)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, chaveConfigCanais, string(b)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "config.alertas", AlvoTipo: "config", AlvoNome: "alertas", Motivo: motivo, Dados: map[string]any{"antes": antes, "depois": depois}})
	})
	if err != nil {
		return AlertasPlataforma{}, err
	}
	return s.estadoDosAlertas(ctx, d)
}

// RegistrarAparelho guarda o aparelho que vai receber a notificação. Registrar o mesmo de novo não muda nada.
func (s *Service) RegistrarAparelho(ctx context.Context, in AparelhoDeAlertaEntrada) (AlertasPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	if s.push == nil || s.push.ChavePublica() == "" {
		return AlertasPlataforma{}, apperr.Conflict("As notificações no telefone não estão configuradas neste servidor.")
	}
	if err := s.push.ValidarEndpoint(ctx, in.Endpoint); err != nil {
		slog.WarnContext(ctx, "console: endereço de push recusado", "err", err)
		return AlertasPlataforma{}, apperr.Invalid(map[string]string{"endpoint": "Este endereço não é de um serviço de notificação conhecido."})
	}
	if err := webpush.ValidarChaves(in.P256dh, in.Auth); err != nil {
		return AlertasPlataforma{}, apperr.Invalid(map[string]string{"p256dh": "As chaves do aparelho são inválidas. Registre o aparelho novamente."})
	}
	nome := cmp.Or(seguranca.ResumirNavegador(authctx.UserAgent(ctx)), "Aparelho")
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// a linha da configuração serializa os registros: o teto vale também com duas abas
		if _, err := lerCanais(ctx, tx, true); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_push_aparelhos WHERE user_id = $1 AND endpoint <> $2`, d.UserID, in.Endpoint).Scan(&n); err != nil {
			return err
		}
		if n >= maxAparelhos {
			return apperr.Conflict(fmt.Sprintf("Há %d aparelhos registrados. Remova um antes de registrar outro.", maxAparelhos))
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_push_aparelhos (id, user_id, endpoint, p256dh, auth, nome, criado_em) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, nome = EXCLUDED.nome
			WHERE (plataforma_push_aparelhos.user_id, plataforma_push_aparelhos.p256dh, plataforma_push_aparelhos.auth) IS DISTINCT FROM (EXCLUDED.user_id, EXCLUDED.p256dh, EXCLUDED.auth)`,
			uuid.Must(uuid.NewV7()), d.UserID, in.Endpoint, in.P256dh, in.Auth, nome, s.Now())
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "alertas.aparelho_registrar", AlvoTipo: "config", AlvoNome: nome, Motivo: motivo})
	})
	if err != nil {
		return AlertasPlataforma{}, err
	}
	return s.estadoDosAlertas(ctx, d)
}

func (s *Service) RemoverAparelho(ctx context.Context, id uuid.UUID, in MotivoDeAlertaEntrada) (AlertasPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return AlertasPlataforma{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var nome string
		err := tx.QueryRow(ctx, `DELETE FROM plataforma_push_aparelhos WHERE id = $1 AND user_id = $2 RETURNING nome`, id, d.UserID).Scan(&nome)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // já removido
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "alertas.aparelho_remover", AlvoTipo: "config", AlvoNome: nome, Motivo: motivo})
	})
	if err != nil {
		return AlertasPlataforma{}, err
	}
	return s.estadoDosAlertas(ctx, d)
}

// TestarAlerta envia um aviso de teste só pelos canais ligados; o desligado é informado e nada sai por ele.
func (s *Service) TestarAlerta(ctx context.Context, in MotivoDeAlertaEntrada) (TesteDeAlerta, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return TesteDeAlerta{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return TesteDeAlerta{}, err
	}
	var c canaisGravados
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { c, e = lerCanais(ctx, tx, false); return }); err != nil {
		return TesteDeAlerta{}, err
	}
	out := TesteDeAlerta{Canais: []ResultadoDeTesteDeAlerta{}}
	push := ResultadoDeTesteDeAlerta{Canal: canalPush, Mensagem: "Notificação no telefone desligada: nada foi enviado."}
	if c.Push {
		n, err := s.empurrar(ctx, &d.UserID, "Alerta de teste", "Console do Nitrous")
		switch {
		case err != nil:
			return TesteDeAlerta{}, err
		case n == 0:
			push.Mensagem = "Nenhum aparelho recebeu. Registre este aparelho e tente novamente."
		default:
			push.Enviado, push.Mensagem = true, "Notificação enviada."
		}
	}
	wa := ResultadoDeTesteDeAlerta{Canal: canalWhatsApp, Mensagem: "WhatsApp desligado: nada foi enviado."}
	if c.WhatsApp {
		n, err := s.mandarWhatsApp(ctx, "Nitrous · Alerta de teste\nNenhuma ação é necessária.")
		switch {
		case err != nil:
			return TesteDeAlerta{}, err
		case n == 0:
			wa.Mensagem = "O WhatsApp não foi enviado. Confira a conexão da plataforma e o celular confirmado na sua conta."
		default:
			wa.Enviado, wa.Mensagem = true, "WhatsApp enviado."
		}
	}
	out.Canais = append(out.Canais, push, wa)
	if c.Push || c.WhatsApp {
		err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
			return s.auditarTx(ctx, tx, d, Acao{Nome: "alertas.teste", AlvoTipo: "config", AlvoNome: "alertas", Motivo: motivo, Dados: map[string]any{"push": push.Enviado, "whatsapp": wa.Enviado}})
		})
	}
	return out, err
}

// empurrar manda a notificação aos aparelhos (de uma pessoa ou de todos os donos atuais) e diz quantos receberam.
func (s *Service) empurrar(ctx context.Context, pessoa *uuid.UUID, titulo, area string) (int, error) {
	if s.push == nil {
		return 0, nil
	}
	type alvo struct {
		id    uuid.UUID
		email string
		a     webpush.Assinatura
	}
	var alvos []alvo
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// quem saiu da lista de donos deixa de receber: a conferência é a cada envio
		rows, err := tx.Query(ctx, `SELECT p.id, u.email, p.endpoint, p.p256dh, p.auth FROM plataforma_push_aparelhos p JOIN users u ON u.id = p.user_id
			WHERE u.ativo AND ($1::uuid IS NULL OR p.user_id = $1) ORDER BY p.criado_em, p.id`, pessoa)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x alvo
			if err := rows.Scan(&x.id, &x.email, &x.a.Endpoint, &x.a.P256dh, &x.a.Auth); err != nil {
				return err
			}
			if s.ehDono(x.email) {
				alvos = append(alvos, x)
			}
		}
		return rows.Err()
	})
	if err != nil || len(alvos) == 0 {
		return 0, err
	}
	carga, err := json.Marshal(map[string]string{"titulo": titulo, "texto": area, "link": "/#resumo"})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, x := range alvos {
		c, cancela := context.WithTimeout(ctx, 10*time.Second)
		err := s.push.Enviar(c, x.a, carga, "normal")
		cancela()
		switch {
		case err == nil:
			n++
		case errors.Is(err, webpush.ErrExpirada):
			if e := s.db.SysTx(ctx, func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, `DELETE FROM plataforma_push_aparelhos WHERE id = $1`, x.id)
				return e
			}); e != nil {
				return n, e
			}
		default:
			slog.WarnContext(ctx, "console: notificação de alerta", "err", err)
		}
	}
	return n, nil
}

// mandarWhatsApp envia o texto ao celular confirmado de cada dono e diz para quantos saiu.
func (s *Service) mandarWhatsApp(ctx context.Context, corpo string) (int, error) {
	if s.provWA == nil || s.fones == nil {
		return 0, nil
	}
	numeros, err := s.fones.CelularesDosDonos(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, para := range numeros {
		c, cancela := context.WithTimeout(ctx, 20*time.Second)
		_, err := s.provWA.Enviar(c, mensagemDeAlerta(para, strings.TrimSpace(corpo)))
		cancela()
		if err != nil {
			slog.WarnContext(ctx, "console: alerta por WhatsApp", "err", err)
			continue
		}
		n++
	}
	return n, nil
}
