package rotuloslog

// Rótulos do que o REG-06A passou a registrar. Inicializa como variável para valer antes do init() que monta o dicionário.
var _ = func() bool {
	entidades["chamado_suporte"] = "Chamado de suporte"
	entidades["trilha_acesso"] = "Trilha de acesso"
	for k, v := range map[string]string{
		"aberto": "Aberto", "email_alterado": "E-mail de acesso alterado", "email_confirmado": "E-mail confirmado",
		"email_troca_cancelada": "Alteração de e-mail cancelada", "email_troca_solicitada": "Alteração de e-mail solicitada",
		"inativada": "Inativada", "rascunho_descartado": "Rascunho descartado", "retencao_alterada": "Prazo de guarda alterado",
		"revogada_por_reuso": "Acesso revogado: credencial já utilizada",
	} {
		if _, ok := acoes[k]; !ok {
			acoes[k] = v
		}
	}
	return true
}()
