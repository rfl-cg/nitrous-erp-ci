package itens

// PaisPrimeiro são as condições dos dois passos de um UPDATE que pode alcançar um produto e as variações dele: primeiro os
// produtos, depois as variações. O gatilho app_itens_catalogo da variação atualiza o pai; num comando só, quando a variação vem
// antes do pai na tabela, o Postgres recusa o comando inteiro (27000). `apelido` é o prefixo das colunas, como «a.».
func PaisPrimeiro(apelido string) [2]string {
	return [2]string{apelido + "pai_id IS NULL", apelido + "pai_id IS NOT NULL"}
}
