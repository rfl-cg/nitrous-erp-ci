package iam

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// SugestaoPermissoesInput é o cargo descrito pelo administrador, em linguagem natural.
type SugestaoPermissoesInput struct {
	Descricao string `json:"descricao" minLength:"5" maxLength:"1000" doc:"Cargo e rotina da pessoa, em linguagem natural (ex.: «caixa da loja: vende e recebe, não altera estoque»)"`
}

// SugestaoPermissoes é só uma sugestão: nada é salvo. A tela mostra, o administrador revisa e salva pelo
// mesmo caminho do grupo (PUT/POST /grupos-acesso), que reaplica as travas de escalada.
type SugestaoPermissoes struct {
	Permissoes  []string `json:"permissoes" doc:"Chaves existentes no catálogo que o solicitante pode conceder, na ordem do catálogo"`
	Explicacao  string   `json:"explicacao" doc:"Por que o assistente escolheu essas permissões"`
	Descartadas int      `json:"descartadas" doc:"Chaves propostas pelo modelo que não existem no catálogo e foram ignoradas"`
	SemPoder    []string `json:"sem_poder" doc:"Permissões do catálogo sugeridas que o solicitante não tem e, por isso, não pode conceder"`
	Provedor    string   `json:"provedor"`
	Modelo      string   `json:"modelo"`
}

const sistemaPermissoes = `Você ajuda a montar grupos de permissões de um ERP para comércio e varejo no Brasil.
Receberá a descrição de um cargo e o catálogo de permissões (uma por linha, "chave — nome", agrupadas por módulo).
Escolha o MENOR conjunto de permissões que o cargo precisa para trabalhar (princípio do menor privilégio).
Use somente chaves do catálogo, exatamente como escritas; nunca use curingas como "*" nem invente chaves.
Na dúvida entre dar e não dar uma permissão de excluir, configurar ou emitir nota, não dê.
Responda só com JSON, sem texto fora dele: {"permissoes":["chave",...],"explicacao":"uma ou duas frases em português do Brasil"}`

const (
	msgSemIA           = "Nenhum provedor de IA configurado. Solicite ao administrador do sistema que cadastre uma chave; enquanto isso, selecione as permissões manualmente."
	msgIAFalhou        = "Não foi possível obter a sugestão do assistente. Tente novamente mais tarde."
	msgMuitasSugestoes = "Muitas sugestões em pouco tempo. Tente novamente em instantes."
	// Cada pessoa (ou chave de API) pede no máximo sugestaoMaxPorMinuto vezes por minuto: cada pedido gasta o provedor.
	sugestaoMaxPorMinuto = 10
)

// catalogoChaves devolve as chaves do catálogo, na ordem, e o texto enviado ao modelo.
func catalogoChaves() ([]string, string) {
	var chaves []string
	var b strings.Builder
	for _, m := range perms.Catalogo {
		b.WriteString("\n## " + m.Modulo + "\n")
		for _, p := range m.Itens {
			if slices.Contains(chaves, p.Chave) {
				continue
			}
			chaves = append(chaves, p.Chave)
			b.WriteString(p.Chave + " — " + p.Nome + "\n")
		}
	}
	return chaves, b.String()
}

// extrairJSON acha o objeto JSON da resposta mesmo se o modelo o cercar de texto ou de ```.
func extrairJSON(s string) []byte {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return nil
	}
	return []byte(s[i : j+1])
}

// SugerirPermissoes pede ao assistente de IA um conjunto de permissões para o cargo descrito. É só leitura:
// a resposta passa pelo catálogo real (chave desconhecida é descartada) e pelo que o usuário pode conceder;
// quem decide e salva é o administrador, pelo SalvarGrupo.
func (s *Service) SugerirPermissoes(ctx context.Context, in SugestaoPermissoesInput) (SugestaoPermissoes, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return SugestaoPermissoes{}, err
	}
	pr := authctx.Atual(ctx)
	quem := pr.TenantID.String() + "/" + pr.UserID.String() + "/" + pr.APIKeyID.String()
	if espera, ok := s.sugestaoLimite.Permitir(quem); !ok {
		return SugestaoPermissoes{}, apperr.TooManyRequests(msgMuitasSugestoes, espera)
	}
	desc := strings.TrimSpace(in.Descricao)
	if len([]rune(desc)) < 5 {
		return SugestaoPermissoes{}, apperr.Invalid(map[string]string{"descricao": "Descreva o cargo com pelo menos 5 caracteres."})
	}
	if s.IA == nil || s.ComRazao == nil {
		return SugestaoPermissoes{}, apperr.Conflict(msgSemIA)
	}
	p, err := s.IA.Get("")
	if err != nil {
		return SugestaoPermissoes{}, apperr.Conflict(msgSemIA)
	}
	chaves, texto := catalogoChaves()
	r, err := ai.Run(ctx, s.ComRazao(p), ai.Request{System: sistemaPermissoes, Messages: []ai.Message{{Role: ai.User, Content: "Catálogo de permissões:\n" + texto + "\nCargo: " + desc}}, MaxTokens: 2048}, nil, 1)
	if err != nil {
		if _, _, ok := iagasto.Recusa(err); ok {
			return SugestaoPermissoes{}, err
		}
		// O detalhe (status e trecho da resposta do provedor) fica no log; quem usa a tela recebe só a mensagem genérica.
		slog.ErrorContext(ctx, "iam: sugestão de permissões falhou no provedor de IA", "err", err)
		return SugestaoPermissoes{}, apperr.Conflict(msgIAFalhou)
	}
	var bruto struct {
		Permissoes []string `json:"permissoes"`
		Explicacao string   `json:"explicacao"`
	}
	if j := extrairJSON(r.Text); j == nil || json.Unmarshal(j, &bruto) != nil {
		return SugestaoPermissoes{}, apperr.Conflict("O assistente respondeu em um formato inesperado. Tente novamente ou selecione as permissões manualmente.")
	}
	proposta := map[string]bool{}
	out := SugestaoPermissoes{Permissoes: []string{}, SemPoder: []string{}, Explicacao: strings.TrimSpace(bruto.Explicacao), Provedor: r.Provider, Modelo: r.Model}
	for _, k := range bruto.Permissoes {
		k = strings.TrimSpace(k)
		if proposta[k] {
			continue
		}
		proposta[k] = true
		if !slices.Contains(chaves, k) {
			out.Descartadas++
		}
	}
	for _, k := range chaves { // ordem do catálogo, sem repetidas
		if !proposta[k] {
			continue
		}
		if perms.PodeConceder(ctx, []string{k}) {
			out.Permissoes = append(out.Permissoes, k)
		} else {
			out.SemPoder = append(out.SemPoder, k)
		}
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia", pr.UserID, "sugestao_permissoes", map[string]any{"provedor": out.Provedor, "modelo": out.Modelo, "sugeridas": len(out.Permissoes), "descartadas": out.Descartadas, "tokens": r.Usage})
	})
	return out, nil
}
