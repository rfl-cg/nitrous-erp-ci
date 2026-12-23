// Package onboarding guarda o progresso do «Configurar o Nitrous» (docs/modulos/onboarding.md): o estado de cada passo,
// por empresa e por pessoa, para retomar em qualquer aparelho. HTTP e MCP chamam o mesmo service. O estado «feito» também
// vem dos dados que já existem (CNPJ da loja, logomarca, ramos): é calculado na leitura, nunca gravado.
package onboarding

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// Encerrar grava o encerramento do primeiro acesso (E-04) com a ação concluir ou dispensar. Quem monta o service
// passa o do iam, para a configuração nova e o assistente antigo andarem juntos até a ONB-03.
type Encerrar func(ctx context.Context, acao string) error

type Service struct {
	db       *db.DB
	encerrar Encerrar
}

func NewService(d *db.DB, encerrar Encerrar) *Service { return &Service{db: d, encerrar: encerrar} }

const permEmpresa = "config.empresa"

type def struct {
	id, titulo, grupo string
	pessoa            bool // estado por pessoa; senão, um só para a empresa
	contado           bool // entra no «n de 13» e na porcentagem
	legado            bool // empresa que já fez o primeiro acesso (E-04) já tem este passo feito
}

// passosDef é a lista fechada e ordenada de passos (a tela 0, do código do e-mail, não é um passo).
var passosDef = []def{
	{"ola", "Olá", "Boas-vindas", false, true, true},
	{"cnpj", "Sua empresa pelo CNPJ", "Sua empresa", false, true, true},
	{"segmento", "O que vocês vendem", "Sua empresa", false, true, true},
	{"lojas", "Suas lojas", "Sua empresa", false, true, true},
	{"marca", "A cara da empresa", "Sua empresa", false, true, true},
	{"dados", "Trazer seus dados", "Seu dia a dia", false, true, false},
	{"receber", "Como você recebe", "Seu dia a dia", false, true, false},
	{"notas", "Notas fiscais", "Seu dia a dia", false, true, false},
	{"equipe", "Sua equipe", "Equipe e segurança", false, true, false},
	{"conectar", "Conectar", "Equipe e segurança", false, true, false},
	{"foto", "Sua foto", "Seu acesso", true, true, false},
	{"proteger", "Proteger sua conta", "Equipe e segurança", true, true, false},
	{"bolso", "No seu bolso", "Equipe e segurança", true, true, false},
	{"tour", "Conheça o Nitrous", "Equipe e segurança", true, true, false},
	{"pronto", "Tudo pronto", "Pronto", false, false, false},
}

// soConvidado são os passos que só aparecem no fluxo curto de quem entrou por convite (§3).
var soConvidado = map[string]bool{"foto": true}

// ConviteOnboarding é o fluxo curto de quem entrou por convite: existe para quem foi convidado, pendente até terminar ou pular.
type ConviteOnboarding struct {
	Pendente bool   `json:"pendente" doc:"O fluxo curto ainda deve abrir sozinho"`
	Quem     string `json:"quem" doc:"Nome de quem convidou; vazio quando não se sabe"`
	Grupo    string `json:"grupo" doc:"Grupo de acesso da pessoa"`
}

// Segmentos são os ramos de venda da empresa. Só ordenam e sugerem; nada some por causa deles.
var Segmentos = []string{"varejo", "atacado", "externas", "ecommerce", "servicos"}

type PassoOnboarding struct {
	ID           string     `json:"id" doc:"ola, cnpj, segmento, lojas, marca, dados, receber, notas, equipe, conectar, foto (só convidado), proteger, bolso, tour ou pronto"`
	Titulo       string     `json:"titulo"`
	Grupo        string     `json:"grupo" doc:"Agrupamento mostrado no progresso"`
	Escopo       string     `json:"escopo" enum:"empresa,pessoa" doc:"empresa: um estado só para a empresa; pessoa: um por usuário"`
	Estado       string     `json:"estado" enum:"feito,pulado,pendente" doc:"Estado efetivo: um passo pulado ou pendente vira feito quando o dado passa a existir"`
	Origem       string     `json:"origem" enum:"marcado,dados,legado,nenhuma" doc:"De onde vem o estado: marcado pela pessoa, calculado dos dados, da empresa antiga ou ainda sem marca"`
	Contado      bool       `json:"contado" doc:"Entra no «n de 13» e na porcentagem"`
	Permitido    bool       `json:"permitido" doc:"false: falta permissão; o passo aparece como «Pedir a quem administra» e não conta no progresso"`
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty"`
}

type StatusOnboarding struct {
	Passos     []PassoOnboarding `json:"passos"`
	Total      int               `json:"total" doc:"Passos contados e permitidos para quem pergunta"`
	Feitos     int               `json:"feitos"`
	Pulados    int               `json:"pulados"`
	Percentual int               `json:"percentual" doc:"Feitos sobre o total, de 0 a 100"`
	OndeParou  string            `json:"onde_parou" doc:"Primeiro passo pendente na ordem; sem pendente, o primeiro pulado; sem nenhum, pronto"`
	Segmentos  []string          `json:"segmentos" doc:"Ramos de venda da empresa (varejo, atacado, externas, ecommerce, servicos)"`
	Concluido  bool              `json:"concluido" doc:"A configuração foi concluída (passo pronto feito)"`
	Sugestoes  SugestoesRamo     `json:"sugestoes" doc:"O que os ramos sugerem nas formas de pagamento e nos grupos de acesso"`
	// Acompanha decide no servidor quem vê «Continue configurando» (§5): quem usa o sistema sem ter passado pela configuração
	// nova não ganha o cartão porque outra pessoa marcou um passo da empresa.
	Acompanha bool `json:"acompanha" doc:"A pessoa passou pela configuração nova: entrou por convite, marcou um passo seu ou administra a empresa e há passo marcado. Sem isso, o cartão só aparece para quem administra, enquanto o checklist não termina"`
	// Convite só vem para quem entrou por convite.
	Convite *ConviteOnboarding `json:"convite,omitempty" required:"false"`
}

type linha struct {
	estado string
	quando time.Time
}

func (s *Service) Status(ctx context.Context) (StatusOnboarding, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return StatusOnboarding{}, err
	}
	var out StatusOnboarding
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = ler(ctx, tx, p)
		return err
	})
	return out, err
}

func ler(ctx context.Context, tx pgx.Tx, p authctx.Principal) (StatusOnboarding, error) {
	marcas := map[string]linha{}
	rows, err := tx.Query(ctx, `SELECT passo, estado, atualizado_em FROM onboarding_passos WHERE passo <> ALL($2::text[]) OR user_id = $1 ORDER BY atualizado_em`, p.UserID, idsPessoa())
	if err != nil {
		return StatusOnboarding{}, err
	}
	for rows.Next() {
		var id, estado string
		var q time.Time
		if err := rows.Scan(&id, &estado, &q); err != nil {
			rows.Close()
			return StatusOnboarding{}, err
		}
		marcas[id] = linha{estado, q} // a mais recente vence
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return StatusOnboarding{}, err
	}

	var segmentos []string
	var legado, temCNPJ, temLogo bool
	if err := tx.QueryRow(ctx, `SELECT segmentos, primeiro_acesso_em IS NOT NULL,
		EXISTS (SELECT 1 FROM lojas WHERE coalesce(cnpj, '') <> ''), EXISTS (SELECT 1 FROM lojas WHERE logo_id IS NOT NULL)
		FROM tenants WHERE id = app_tenant()`).Scan(&segmentos, &legado, &temCNPJ, &temLogo); err != nil {
		return StatusOnboarding{}, err
	}
	dados, formasPadrao, err := dadosDoDiaADia(ctx, tx)
	if err != nil {
		return StatusOnboarding{}, err
	}
	dados["cnpj"], dados["segmento"], dados["marca"] = temCNPJ, len(segmentos) > 0, temLogo
	if err := feitoPelosDados(ctx, tx, p.UserID, dados); err != nil {
		return StatusOnboarding{}, err
	}
	convite, err := lerConvite(ctx, tx, p.UserID)
	if err != nil {
		return StatusOnboarding{}, err
	}

	out := StatusOnboarding{Passos: make([]PassoOnboarding, 0, len(passosDef)), Segmentos: segmentos, Sugestoes: Sugestoes(segmentos), Convite: convite, Acompanha: convite != nil}
	out.Sugestoes.FormasPadrao = formasPadrao
	if out.Segmentos == nil {
		out.Segmentos = []string{}
	}
	for _, d := range passosDef {
		if soConvidado[d.id] && convite == nil {
			continue
		}
		ps := PassoOnboarding{ID: d.id, Titulo: d.titulo, Grupo: d.grupo, Escopo: "empresa", Estado: "pendente", Origem: "nenhuma", Contado: d.contado, Permitido: podePasso(p, d)}
		if d.pessoa {
			ps.Escopo = "pessoa"
		}
		m, marcado := marcas[d.id]
		// das marcas de passo da pessoa a consulta só traz as dela; as da empresa só contam para quem a administra
		if marcado && (d.pessoa || p.Can(permEmpresa)) {
			out.Acompanha = true
		}
		if marcado {
			ps.Estado, ps.Origem = m.estado, "marcado"
			q := m.quando
			ps.AtualizadoEm = &q
		}
		switch {
		case ps.Estado == "feito":
		case dados[d.id]:
			ps.Estado, ps.Origem = "feito", "dados"
		case !marcado && legado && d.legado:
			ps.Estado, ps.Origem = "feito", "legado"
		}
		if ps.Permitido && d.contado {
			out.Total++
			switch ps.Estado {
			case "feito":
				out.Feitos++
			case "pulado":
				out.Pulados++
			}
		}
		if d.id == "pronto" {
			out.Concluido = ps.Estado == "feito"
		}
		out.Passos = append(out.Passos, ps)
	}
	if out.Total > 0 {
		out.Percentual = out.Feitos * 100 / out.Total
	}
	out.OndeParou = ondeParou(out.Passos)
	return out, nil
}

func ondeParou(ps []PassoOnboarding) string {
	for _, alvo := range []string{"pendente", "pulado"} {
		for _, p := range ps {
			if p.Contado && p.Permitido && p.Estado == alvo {
				return p.ID
			}
		}
	}
	return "pronto"
}

func idsPessoa() []string {
	var ids []string
	for _, d := range passosDef {
		if d.pessoa {
			ids = append(ids, d.id)
		}
	}
	return ids
}

func achar(id string) (def, bool) {
	for _, d := range passosDef {
		if d.id == id {
			return d, true
		}
	}
	return def{}, false
}

// gravar marca o passo. PassoOnboarding da empresa: uma linha só, do último a mexer; passo da pessoa: a linha dela.
func gravar(ctx context.Context, tx pgx.Tx, user uuid.UUID, d def, estado string) error {
	if !d.pessoa {
		if _, err := tx.Exec(ctx, `DELETE FROM onboarding_passos WHERE passo = $1 AND user_id <> $2`, d.id, user); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO onboarding_passos (tenant_id, user_id, passo, estado) VALUES (app_tenant(), $1, $2, $3)
		ON CONFLICT (tenant_id, user_id, passo) DO UPDATE SET estado = EXCLUDED.estado, atualizado_em = now()`, user, d.id, estado)
	return err
}

func exigirPessoa(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.UserID == uuid.Nil {
		return p, apperr.Forbidden("A configuração é marcada por uma pessoa, não por chave de API.")
	}
	return p, nil
}

// MarcarPasso grava o estado de um passo e devolve o status novo.
func (s *Service) MarcarPasso(ctx context.Context, id, estado string) (StatusOnboarding, error) {
	p, err := exigirPessoa(ctx)
	if err != nil {
		return StatusOnboarding{}, err
	}
	if id == passoConvite {
		return s.marcarConvite(ctx, p, estado)
	}
	d, ok := achar(id)
	if !ok {
		return StatusOnboarding{}, apperr.Invalid(map[string]string{"passo": "PassoOnboarding desconhecido."})
	}
	if !slices.Contains([]string{"feito", "pulado", "pendente"}, estado) {
		return StatusOnboarding{}, apperr.Invalid(map[string]string{"estado": "Use feito, pulado ou pendente."})
	}
	if !d.pessoa {
		if err := perms.Require(ctx, permEmpresa); err != nil {
			return StatusOnboarding{}, err
		}
	}
	var out StatusOnboarding
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := gravar(ctx, tx, p.UserID, d, estado); err != nil {
			return err
		}
		out, err = ler(ctx, tx, p)
		return err
	})
	return out, err
}

type SegmentosOnboardingInput struct {
	Segmentos []string `json:"segmentos" maxItems:"5" uniqueItems:"true" doc:"Ramos de venda: varejo, atacado, externas, ecommerce, servicos. Vazio limpa a escolha." example:"[\"varejo\"]"`
}

// DefinirSegmentos grava os ramos da empresa (na ordem canônica, sem repetir). Só ordenam e sugerem.
func (s *Service) DefinirSegmentos(ctx context.Context, in SegmentosOnboardingInput) (StatusOnboarding, error) {
	p, err := exigirPessoa(ctx)
	if err != nil {
		return StatusOnboarding{}, err
	}
	if err := perms.Require(ctx, permEmpresa); err != nil {
		return StatusOnboarding{}, err
	}
	pedidos := map[string]bool{}
	for _, sg := range in.Segmentos {
		if !slices.Contains(Segmentos, sg) {
			return StatusOnboarding{}, apperr.Invalid(map[string]string{"segmentos": "Ramo desconhecido: " + sg + "."})
		}
		pedidos[sg] = true
	}
	lista := make([]string, 0, len(pedidos))
	for _, sg := range Segmentos {
		if pedidos[sg] {
			lista = append(lista, sg)
		}
	}
	var out StatusOnboarding
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE tenants SET segmentos = $1 WHERE id = app_tenant()`, lista); err != nil {
			return err
		}
		out, err = ler(ctx, tx, p)
		return err
	})
	return out, err
}

type ConcluirOnboardingInput struct {
	Acao string `json:"acao" enum:"concluir,dispensar" doc:"concluir: terminou; dispensar: «Terminar depois». O mesmo de POST /primeiro-acesso/encerrar"`
}

// Concluir encerra a configuração: concluir marca «Tudo pronto»; dispensar só leva ao Início sem perder nada. Nos dois
// casos o primeiro acesso antigo (E-04) é encerrado junto, quando a pessoa é a dona da empresa nova.
func (s *Service) Concluir(ctx context.Context, in ConcluirOnboardingInput) (StatusOnboarding, error) {
	p, err := exigirPessoa(ctx)
	if err != nil {
		return StatusOnboarding{}, err
	}
	if in.Acao != "concluir" && in.Acao != "dispensar" {
		return StatusOnboarding{}, apperr.Invalid(map[string]string{"acao": "Use concluir ou dispensar."})
	}
	if err := perms.Require(ctx, permEmpresa); err != nil {
		return StatusOnboarding{}, err
	}
	if in.Acao == "concluir" {
		d, _ := achar("pronto")
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return gravar(ctx, tx, p.UserID, d, "feito") }); err != nil {
			return StatusOnboarding{}, err
		}
	}
	if err := s.encerrarSeDono(ctx, p, in.Acao); err != nil {
		return StatusOnboarding{}, err
	}
	return s.Status(ctx)
}

// PularTudo marca como pulado tudo o que ainda não está feito («Pular tudo e ir para o Início») e dispensa o primeiro acesso.
func (s *Service) PularTudo(ctx context.Context) (StatusOnboarding, error) {
	p, err := exigirPessoa(ctx)
	if err != nil {
		return StatusOnboarding{}, err
	}
	if err := perms.Require(ctx, permEmpresa); err != nil {
		return StatusOnboarding{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := ler(ctx, tx, p)
		if err != nil {
			return err
		}
		for _, ps := range atual.Passos {
			if !ps.Contado || !ps.Permitido || ps.Estado != "pendente" {
				continue
			}
			d, _ := achar(ps.ID)
			if err := gravar(ctx, tx, p.UserID, d, "pulado"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return StatusOnboarding{}, err
	}
	if err := s.encerrarSeDono(ctx, p, "dispensar"); err != nil {
		return StatusOnboarding{}, err
	}
	return s.Status(ctx)
}

func (s *Service) encerrarSeDono(ctx context.Context, p authctx.Principal, acao string) error {
	if s.encerrar == nil {
		return nil
	}
	var dono bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(primeiro_acesso_user_id = $1 AND primeiro_acesso_em IS NULL, false) FROM tenants WHERE id = app_tenant()`, p.UserID).Scan(&dono)
	}); err != nil || !dono {
		return err
	}
	return s.encerrar(ctx, acao)
}
