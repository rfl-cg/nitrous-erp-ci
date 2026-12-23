package itens

// RegrasFiscaisEfetivasSQL é a expressão SQL das regras fiscais que valem para o item de apelido `a` na consulta: as do próprio
// produto e, se ele não tem nenhuma, as do grupo de produtos dele. Só o grupo do produto vale: o grupo pai não é herdado, como
// mostra o cadastro. Todo caminho que lê as regras do item para calcular imposto usa esta expressão, para a prioridade ficar num
// lugar só. O cadastro, as listas e a exportação continuam lendo só as regras do próprio item.
func RegrasFiscaisEfetivasSQL(a string) string {
	proprias := a + ".regras_fiscais"
	return "CASE WHEN " + proprias + " = '[]'::jsonb THEN coalesce((SELECT gp.regras_fiscais FROM grupos_produtos gp WHERE gp.id = " +
		a + ".grupo_id), '[]'::jsonb) ELSE " + proprias + " END"
}
