package acesso

// Classes de campo sensível (PERM-17, docs/modulos/permissoes-v2.md §13): o catálogo, os modos e a combinação das regras da empresa,
// dos grupos e da pessoa. A leitura do banco está em campos_leitura.go; o que aplica o modo na resposta, em moldar.go.
//
// Nada disto vale em compat: sem linha em politica_campos, ou com o módulo da classe fora do «ativo», todo mundo recebe «ver» e o custo
// continua só pela regra de sempre (relatorios.custos.ver e a exceção do cadastro do item).

import (
	"context"
	"maps"
	"slices"

	"nitrous/api/internal/platform/authctx"
)

// Classes de campo. «credencial» (certificado, senhas, tokens) não é configurável: nunca sai, por invariante.
const (
	ClasseCusto       = "custo"
	ClasseComissao    = "comissao"
	ClassePessoal     = "pessoal"
	ClasseContato     = "contato"
	ClasseCredito     = "credito"
	ClasseBancario    = "bancario"
	ClasseFuncionario = "funcionario"
)

// Modos de um campo, do mais aberto ao mais fechado (§13.2).
const (
	CampoVer      = "ver"      // o valor
	CampoRevelar  = "revelar"  // mascarado, com «Mostrar» (registra o acesso)
	CampoMascarar = "mascarar" // sempre mascarado
	CampoOcultar  = "ocultar"  // o campo não vem
)

// InfoClasse descreve uma classe para a tela de configuração.
type InfoClasse struct {
	Classe    string   `json:"classe"`
	Nome      string   `json:"nome"`
	Descricao string   `json:"descricao"`
	Modos     []string `json:"modos" doc:"Modos que a classe aceita (valores em dinheiro e percentuais não se mascaram)"`
	LigaEm    string   `json:"modulo" doc:"Módulo do acesso_config que ativa a classe (aplica-se apenas com o módulo em modo ativo)"`
}

var (
	soVerOcultar = []string{CampoVer, CampoOcultar}
	todosOsModos = []string{CampoVer, CampoRevelar, CampoMascarar, CampoOcultar}
)

var classesCampo = []InfoClasse{
	{ClasseCusto, "Custo e margem", "Custo, custo médio, margem, lucro e markup. Quem não tem «Ver custo» permanece sem acesso.", soVerOcultar, "estoque"},
	{ClasseComissao, "Comissão", "Percentual e valor de comissão.", soVerOcultar, "vendas"},
	{ClassePessoal, "Dados pessoais", "CPF, RG e data de nascimento.", todosOsModos, "clientes"},
	{ClasseContato, "Contato", "Telefone, e-mail e endereço.", todosOsModos, "clientes"},
	{ClasseCredito, "Crédito", "Limite de crédito, em aberto e situação financeira.", soVerOcultar, "clientes"},
	{ClasseBancario, "Dados bancários", "Agência, conta e chave Pix.", todosOsModos, "clientes"},
	{ClasseFuncionario, "Dados de funcionário", "IPs permitidos e horário de acesso.", soVerOcultar, "config"},
}

// CatalogoClasses devolve as classes, na ordem da tela.
func CatalogoClasses() []InfoClasse { return slices.Clone(classesCampo) }

// InfoDaClasse devolve a classe do catálogo.
func InfoDaClasse(c string) (InfoClasse, bool) {
	for _, i := range classesCampo {
		if i.Classe == c {
			return i, true
		}
	}
	return InfoClasse{}, false
}

// ModuloDaClasse é a chave de acesso_config.modo que liga a classe.
func ModuloDaClasse(c string) string {
	i, _ := InfoDaClasse(c)
	return i.LigaEm
}

// GrauCampo ordena os modos: maior = mostra mais. Modo desconhecido é o mais fechado.
func GrauCampo(m string) int {
	switch m {
	case CampoVer:
		return 3
	case CampoRevelar:
		return 2
	case CampoMascarar:
		return 1
	}
	return 0
}

// RegraCampo é uma linha de politica_campos como o motor a lê (GrupoTipo só nas linhas de grupo).
type RegraCampo struct {
	SujeitoTipo string    `json:"sujeito_tipo"`
	GrupoTipo   TipoGrupo `json:"grupo_tipo,omitempty"`
	Classe      string    `json:"classe"`
	Modo        string    `json:"modo"`
}

// ResolverCampos combina as regras que valem para uma pessoa, com a mesma ordem de força dos limites (§5.4): a linha da pessoa vale mais
// que as dos grupos; entre grupos papel e complemento vale a mais aberta; sem nenhuma, a da empresa; sem ela, «ver». Por cima de tudo, o
// grupo de restrição só fecha. Devolve só as classes que ficaram abaixo de «ver» (nil = nada restrito).
func ResolverCampos(regras []RegraCampo) map[string]string {
	var out map[string]string
	for _, c := range classesCampo {
		var pessoa, grupo, empresa, teto string
		for _, r := range regras {
			if r.Classe != c.Classe {
				continue
			}
			switch {
			case r.SujeitoTipo == SujeitoUsuario:
				pessoa = r.Modo
			case r.SujeitoTipo == SujeitoEmpresa:
				empresa = r.Modo
			case r.SujeitoTipo == SujeitoGrupo && r.GrupoTipo == TipoRestricao:
				if teto == "" || GrauCampo(r.Modo) < GrauCampo(teto) {
					teto = r.Modo
				}
			case r.SujeitoTipo == SujeitoGrupo:
				if grupo == "" || GrauCampo(r.Modo) > GrauCampo(grupo) {
					grupo = r.Modo
				}
			}
		}
		modo := CampoVer
		switch {
		case pessoa != "":
			modo = pessoa
		case grupo != "":
			modo = grupo
		case empresa != "":
			modo = empresa
		}
		if teto != "" && GrauCampo(teto) < GrauCampo(modo) {
			modo = teto
		}
		if modo != CampoVer {
			if out == nil {
				out = map[string]string{}
			}
			out[c.Classe] = modo
		}
	}
	return out
}

// ModoCampoDe é o modo da classe para o principal («ver» sem restrição).
func ModoCampoDe(p authctx.Principal, classe string) string {
	if m, ok := p.Campos[classe]; ok {
		return m
	}
	return CampoVer
}

// ModoCampo é o modo da classe para quem está no contexto.
func ModoCampo(ctx context.Context, classe string) string {
	return ModoCampoDe(authctx.Atual(ctx), classe)
}

// Restrito diz se o principal do contexto recebe a classe com alguma restrição (mascarada, a revelar ou oculta).
func Restrito(ctx context.Context, classe string) bool { return ModoCampo(ctx, classe) != CampoVer }

// classeDasColunas é a classe de cada coluna de relatório e de planilha, pelo nome (os relatórios e os arquivos usam os mesmos) e de cada
// campo comparado na mesclagem de cadastros.
var classeDasColunas = map[string]string{
	"cpf": ClassePessoal, "documento": ClassePessoal, "rg": ClassePessoal, "nascimento": ClassePessoal,
	"telefone": ClasseContato, "celular": ClasseContato, "celular2": ClasseContato, "telefone_celular": ClasseContato,
	"email": ClasseContato, "fax": ClasseContato, "cep": ClasseContato, "endereco": ClasseContato, "complemento": ClasseContato,
	"comissao":            ClasseComissao,
	"situacao_financeira": ClasseCredito, "limite_credito": ClasseCredito,
	"CPF/CNPJ": ClassePessoal, "E-mail": ClasseContato, "Telefone": ClasseContato, "Celular": ClasseContato, "data_nascimento": ClassePessoal,
}

// ClasseDaColuna devolve a classe sensível de uma coluna; vazio = não é protegida.
func ClasseDaColuna(coluna string) string { return classeDasColunas[coluna] }

// Texto aplica o modo da classe a um valor que vai dentro de outro texto (o moldador só enxerga campos): oculto vira vazio e mascarado,
// a máscara do formato de «campo».
func Texto(ctx context.Context, classe, campo, v string) string {
	switch ModoCampo(ctx, classe) {
	case CampoVer:
		return v
	case CampoOcultar:
		return ""
	}
	return Mascarar(campo, v)
}

// JuntarCampos soma duas restrições em vigor: em cada classe vale a mais fechada. Usada quando quem grava é uma pessoa e os dados vieram
// de outra (pedido do agente aprovado): o que o autor não via continua gravado como estava.
func JuntarCampos(a, b map[string]string) map[string]string {
	if len(b) == 0 {
		return a
	}
	out := maps.Clone(b)
	for classe, modo := range a {
		if outro, ok := out[classe]; !ok || GrauCampo(modo) < GrauCampo(outro) {
			out[classe] = modo
		}
	}
	return out
}
