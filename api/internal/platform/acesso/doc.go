// Package acesso é o motor de decisão de acesso do Nitrous (Permissões v2, PERM-01; docs/modulos/permissoes-v2.md).
//
// Nesta etapa o motor nasce em modo compatível: a política crua de uma pessoa é a lista de permissões que o principal já traz
// (grupo, ou escopo de chave/OAuth), a compilação a transforma em consulta O(1) e Decidir responde exatamente o que o
// authctx.Principal.Can respondia. O pacote perms virou uma fachada fina sobre ele; nenhum ponto de chamada mudou.
//
// Camadas do algoritmo (spec §6.4), todas neutras no modo compatível: invariantes de plataforma, emergência, contexto,
// permissão (a única ativa hoje), escopo de registro, limites e obrigações.
package acesso
