package mcpserver

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// MCP-06: grupos de tributação, naturezas de operação e configuração da NFS-e. Chamam os mesmos services das rotas HTTP
// (notas.Service e notasservico.Service): permissões, conferência de versão e as recusas de «em uso» são as deles.
// Segredos ficam de fora: a configuração da NFS-e nunca devolve nem aceita senha, PFX ou certificado (o certificado tem a
// exceção própria «Segredos e certificados»).

type ListarTributacoesIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"parte do nome do grupo"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type SalvarTributacaoIn struct {
	ID    string                     `json:"id,omitempty" jsonschema:"id do grupo a editar; vazio: criar um novo"`
	Grupo notas.GrupoTributacaoInput `json:"grupo" jsonschema:"nome e regras do grupo (na edição substitui tudo). Em grupo.versao, envie o atualizado_em lido em ver_tributacao para recusar alteração sobre um grupo já modificado"`
}

type ListarNaturezasIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"parte do nome da natureza"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"apenas as naturezas disponíveis nesta loja (uuid); vazio: todas"`
	Tipo   string `json:"tipo,omitempty" jsonschema:"entrada ou saida; vazio: as duas"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type SalvarNaturezaIn struct {
	ID       string                      `json:"id,omitempty" jsonschema:"id da natureza a editar; vazio: criar uma nova"`
	Natureza notas.NaturezaOperacaoInput `json:"natureza" jsonschema:"os dados da natureza (na edição substitui tudo; grupo_id vem de listar_tributacoes). Em natureza.versao, envie o atualizado_em lido em ver_natureza"`
}

// NfseConfigSaida é o que as ferramentas de configuração da NFS-e devolvem: uma lista de campos permitidos, copiados um a um de
// notasservico.ConfigNFSe em paraNfseConfigSaida. Campo novo do service não chega ao agente sem ser listado aqui, e o certificado
// só aparece como «cadastrado» e validade: nunca o arquivo, a senha nem o titular.
type NfseConfigSaida struct {
	AtualizadoEm                   time.Time                  `json:"atualizado_em" jsonschema:"use como config.versao ao salvar"`
	LojaID                         uuid.UUID                  `json:"loja_id"`
	LojaNome                       string                     `json:"loja_nome"`
	Layout                         string                     `json:"layout" jsonschema:"fixo: padrão nacional"`
	Emissor                        string                     `json:"emissor" jsonschema:"nacional ou simulado (simulado não tem validade fiscal)"`
	Ambiente                       int                        `json:"ambiente" jsonschema:"1 produção, 2 homologação"`
	Serie                          int                        `json:"serie"`
	Ultimo                         int64                      `json:"ultimo" jsonschema:"último número de DPS usado"`
	Regime                         string                     `json:"regime" jsonschema:"sn, sn_excesso, normal ou mei"`
	RegimeEspecial                 int                        `json:"regime_especial" jsonschema:"0 sem regime, 1 cooperativa, 2 estimativa, 3 microempresa municipal, 4 notário/registrador, 5 autônomo, 6 sociedade de profissionais, 9 outros"`
	Apuracao                       int                        `json:"apuracao" jsonschema:"apenas ME/EPP do Simples: 1 tributos federais e ISS pelo SN, 2 federais pelo SN e ISS fora do SN, 3 todos fora do SN"`
	Natureza                       string                     `json:"natureza" jsonschema:"natureza de operação padrão: tributacao_municipio, tributacao_fora, trbc, imune, susp_judicial ou susp_procedimento"`
	InfoComplementar               string                     `json:"info_complementar"`
	IM                             string                     `json:"im" jsonschema:"inscrição municipal do prestador"`
	IBSCBSModo                     string                     `json:"ibscbs_modo,omitempty"`
	IBSCBSProducao                 bool                       `json:"ibscbs_producao" jsonschema:"envio do IBS/CBS em produção liberado na loja (apenas o administrador pode ativar, pela tela); no Simples e no MEI a nota de produção sai sem o grupo (ver ibscbs_fonte)"`
	IBSCBSHomologacao              bool                       `json:"ibscbs_homologacao" jsonschema:"IBS/CBS só nas notas de homologação da loja, para teste (apenas o administrador pode ativar, pela tela); não altera nota de produção"`
	Leiaute102Homologacao          bool                       `json:"leiaute102_homologacao" jsonschema:"notas de homologação da loja no leiaute 1.02 (apenas o administrador pode ativar, pela tela); desativado, é usado o 1.01"`
	Leiaute102Producao             bool                       `json:"leiaute102_producao" jsonschema:"notas de produção da loja no leiaute 1.02 (apenas o administrador pode ativar, pela tela); desativado, é usado o 1.01"`
	Leiaute102ProducaoIndisponivel string                     `json:"leiaute102_producao_indisponivel" jsonschema:"motivo pelo qual o leiaute 1.02 em produção não pode ser ativado; vazio: pode ser ativado"`
	IBSCBSPrazos                   []notasservico.PrazoIBSCBS `json:"ibscbs_prazos" jsonschema:"início da obrigatoriedade do IBS/CBS por serviço (apenas informação)"`
	IBSCBSFonte                    string                     `json:"ibscbs_fonte" jsonschema:"fonte oficial das datas e observações"`
	Empresa                        notasservico.EmpresaNFSe   `json:"empresa" jsonschema:"dados fiscais da loja"`
	CertificadoCadastrado          bool                       `json:"certificado_cadastrado" jsonschema:"falso também quando o usuário não pode ver o certificado"`
	CertificadoValidoAte           *time.Time                 `json:"certificado_valido_ate,omitempty"`
	CertificadoSituacao            string                     `json:"certificado_situacao,omitempty" jsonschema:"valido, vencendo ou vencido"`
	Pendencias                     []string                   `json:"pendencias" jsonschema:"pendências para emitir NFS-e nesta loja"`
}

// paraNfseConfigSaida copia só os campos permitidos; o certificado vira cadastrado/validade.
func paraNfseConfigSaida(c notasservico.ConfigNFSe) NfseConfigSaida {
	o := NfseConfigSaida{AtualizadoEm: c.AtualizadoEm, LojaID: c.LojaID, LojaNome: c.LojaNome, Layout: c.Layout, Emissor: c.Emissor,
		Ambiente: c.Ambiente, Serie: c.Serie, Ultimo: c.Ultimo, Regime: c.Regime, RegimeEspecial: c.RegimeEspecial, Apuracao: c.Apuracao,
		Natureza: c.Natureza, InfoComplementar: c.InfoComplementar, IM: c.IM, IBSCBSModo: c.IBSCBSModo, Empresa: c.Empresa, Pendencias: c.Pendencias,
		IBSCBSHomologacao: c.IBSCBSHomologacao, IBSCBSProducao: c.IBSCBSProducao, IBSCBSPrazos: c.IBSCBSPrazos, IBSCBSFonte: c.IBSCBSFonte,
		Leiaute102Homologacao: c.Leiaute102Homologacao, Leiaute102Producao: c.Leiaute102Producao, Leiaute102ProducaoIndisponivel: c.Leiaute102ProducaoIndisponivel}
	if c.Certificado != nil {
		v := c.Certificado.ValidoAte
		o.CertificadoCadastrado, o.CertificadoValidoAte, o.CertificadoSituacao = true, &v, c.Certificado.Situacao
	}
	return o
}

type ObterConfigNFSeIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"loja (uuid); vazio: a loja da chave"`
}

type SalvarConfigNFSeIn struct {
	LojaID string                       `json:"loja_id,omitempty" jsonschema:"loja (uuid); vazio: a loja da chave"`
	Config notasservico.ConfigNFSeDados `json:"config" jsonschema:"o objeto completo: a gravação substitui tudo, e campo omitido é zerado ou esvaziado (im e info_complementar ficam vazios, ultimo passa a 0); chame obter_config_emissao_servicos antes e envie o objeto completo alterando apenas o necessário (ibscbs_modo vazio mantém o atual). Em config.versao, envie o atualizado_em lido em obter_config_emissao_servicos"`
}

func addFiscalAux(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	if f := d.Fiscal; f != nil {
		// Grupos de tributação
		def(b, &mcp.Tool{Name: "listar_tributacoes", Description: "Lista os grupos de tributação (regras de ICMS, IPI, PIS, COFINS e ST por regime e por estado de destino), com a quantidade de naturezas e produtos que usam cada um. Cada item traz atualizado_em, que serve de versao ao editar.", Annotations: ro},
			func(ctx context.Context, in ListarTributacoesIn) (httpapi.Page[notas.GrupoTributacao], error) {
				return f.ListarGrupos(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
			})
		def(b, &mcp.Tool{Name: "ver_tributacao", Description: "Um grupo de tributação com todas as regras; use o atualizado_em como versao ao editar.", Annotations: ro},
			func(ctx context.Context, in IDIn) (notas.GrupoTributacao, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return notas.GrupoTributacao{}, err
				}
				return f.ObterGrupo(ctx, id)
			})
		def(b, &mcp.Tool{Name: "salvar_tributacao", Description: "Cria (sem id) ou edita um grupo de tributação. As regras definem os impostos calculados nas notas fiscais, por isso o pedido aguarda a aprovação de uma pessoa. Requer escopo mcp:write.", Annotations: escrita},
			func(ctx context.Context, in SalvarTributacaoIn) (notas.GrupoTributacao, error) {
				id, err := uidDeRegistroOpcional(in.ID, "id")
				if err != nil {
					return notas.GrupoTributacao{}, err
				}
				return f.SalvarGrupo(ctx, id, in.Grupo)
			})
		def(b, &mcp.Tool{Name: "excluir_tributacao", Description: "Exclui um grupo de tributação (recusa o que ainda está em uso por naturezas ou produtos). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
			func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
				return excluirAux(in.ID, func(id uuid.UUID) error { return f.ExcluirGrupo(ctx, id) })
			})

		// Naturezas de operação
		def(b, &mcp.Tool{Name: "listar_naturezas", Description: "Lista as naturezas de operação (CFOP interno e interestadual, grupo de tributação, finalidade, padrão por tipo de nota e lojas), com a quantidade de notas que usam cada uma. Cada item traz atualizado_em, que serve de versao ao editar.", Annotations: ro},
			func(ctx context.Context, in ListarNaturezasIn) (httpapi.Page[notas.NaturezaOperacao], error) {
				return f.ListarNaturezas(ctx, notas.FiltroNaturezas{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}, LojaID: in.LojaID, Tipo: in.Tipo})
			})
		def(b, &mcp.Tool{Name: "ver_natureza", Description: "Uma natureza de operação completa; use o atualizado_em como versao ao editar.", Annotations: ro},
			func(ctx context.Context, in IDIn) (notas.NaturezaOperacao, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return notas.NaturezaOperacao{}, err
				}
				return f.ObterNatureza(ctx, id)
			})
		def(b, &mcp.Tool{Name: "salvar_natureza", Description: "Cria (sem id) ou edita uma natureza de operação (CFOP, grupo de tributação, finalidade, padrões e lojas). Define o que as notas novas calculam e qual CFOP levam, por isso o pedido aguarda a aprovação de uma pessoa. Requer escopo mcp:write.", Annotations: escrita},
			func(ctx context.Context, in SalvarNaturezaIn) (notas.NaturezaOperacao, error) {
				id, err := uidDeRegistroOpcional(in.ID, "id")
				if err != nil {
					return notas.NaturezaOperacao{}, err
				}
				return f.SalvarNatureza(ctx, id, in.Natureza)
			})
		def(b, &mcp.Tool{Name: "excluir_natureza", Description: "Exclui uma natureza de operação (recusa a que alguma nota fiscal já usou). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
			func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
				return excluirAux(in.ID, func(id uuid.UUID) error { return f.ExcluirNatureza(ctx, id) })
			})
	}

	// Configuração da NFS-e: sem certificado nem credencial (a saída é o tipo próprio NfseConfigSaida, só com campos permitidos).
	if n := d.NotasServico; n != nil {
		def(b, &mcp.Tool{Name: "obter_config_emissao_servicos", Description: "Configuração de emissão de NFS-e da loja (padrão nacional, ambiente, série, último número, regime, natureza, inscrição municipal, dados fiscais da empresa, pendências para emitir, se o envio do IBS/CBS em produção está liberado e as datas de obrigatoriedade do IBS/CBS por serviço, com a fonte). Nunca devolve certificado nem credenciais. Use o atualizado_em como versao ao salvar.", Annotations: ro},
			func(ctx context.Context, in ObterConfigNFSeIn) (NfseConfigSaida, error) {
				loja, err := uidOpcional(in.LojaID, "loja_id")
				if err != nil {
					return NfseConfigSaida{}, err
				}
				c, err := n.ObterConfig(ctx, loja)
				return paraNfseConfigSaida(c), err
			})
		def(b, &mcp.Tool{Name: "salvar_config_emissao_servicos", Description: "Salva a configuração de emissão de NFS-e da loja (ambiente, série, último número de DPS, regime, apuração, natureza, inscrição municipal, informações complementares, modo IBS/CBS). Altera o cálculo da nota de serviço e o ambiente de emissão, por isso o pedido aguarda a aprovação de uma pessoa. Substitui a configuração inteira: campo omitido é zerado ou esvaziado (im, info_complementar, ultimo), por isso chame obter_config_emissao_servicos antes e envie o objeto completo alterando apenas o necessário. Não aceita certificado nem credenciais. Requer escopo mcp:write.", Annotations: escrita},
			func(ctx context.Context, in SalvarConfigNFSeIn) (NfseConfigSaida, error) {
				loja, err := uidOpcional(in.LojaID, "loja_id")
				if err != nil {
					return NfseConfigSaida{}, err
				}
				c, err := n.SalvarConfig(ctx, loja, in.Config)
				return paraNfseConfigSaida(c), err
			})
	}
}
