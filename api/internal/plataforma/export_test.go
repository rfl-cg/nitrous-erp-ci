package plataforma

// NomeDaTarefa abre a tradução dos rótulos para a guarda de plataforma_test.
var NomeDaTarefa = nomeDaTarefa

// CD-44: a classificação das rotas do console, para a guarda.
var (
	AcessoDoConsole       = acessoDoConsole
	ForaDoPortaoDoConsole = foraDoPortaoDoConsole
)

const MetaOperacaoDoConsole = metaOperacaoDoConsole

// TelasDoConsole devolve tela → rota que a carrega.
func TelasDoConsole() map[string]string {
	m := map[string]string{}
	for _, t := range telasDoConsole {
		m[t.tela] = t.operacao
	}
	return m
}
