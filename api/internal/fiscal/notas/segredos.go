package notas

import "nitrous/api/internal/platform/segredo"

// Colunas cifradas deste pacote (recifrar, contagem em chave anterior, teste de cobertura). O contexto é o de contextoSegredo.
func init() {
	ctxLoja := func(campo string) func(segredo.Linha) string {
		return func(l segredo.Linha) string { return l["tenant_id"] + "/" + l["loja_id"] + "/" + campo }
	}
	for _, c := range []string{"nfce_csc_cifrado", "nfce_csc_cifrado_homologacao", "nfce_csc_cifrado_producao"} {
		segredo.Registrar(segredo.Entrada{Tabela: "fiscal_lojas", Coluna: c, PK: []string{"loja_id"}, Extras: []string{"tenant_id"}, Contexto: ctxLoja("csc")})
	}
	segredo.Registrar(segredo.Entrada{Tabela: "fiscal_certificados", Coluna: "pfx_cifrado", PK: []string{"loja_id"}, Extras: []string{"tenant_id"}, Contexto: ctxLoja("pfx")})
	segredo.Registrar(segredo.Entrada{Tabela: "fiscal_certificados", Coluna: "senha_cifrada", PK: []string{"loja_id"}, Extras: []string{"tenant_id"}, Contexto: ctxLoja("senha")})
}
