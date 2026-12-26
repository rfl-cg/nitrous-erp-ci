// Package acessolog é a trilha de acesso (PERM-27, permissoes-v2.md §20): o livro de leituras sensíveis, exportações, impressões,
// revelações, recusas, decisões de aprovação, emergências e mudanças de política. Só se acrescenta: cada linha leva o hash da anterior
// (cadeia por empresa) e o dia fechado leva uma âncora, de modo que apagar, mudar ou trocar a ordem de uma linha aparece na verificação.
//
// Dois jeitos de escrever:
//   - Registrar: síncrono, na transação do ato (exportar, imprimir, enviar, revelar, emergência, política, aprovação). Se a gravação falha,
//     o ato falha: o dado não sai sem rastro.
//   - Enfileirar: assíncrono, em fila de memória limitada (ver, listar, negado). Nunca bloqueia nem falha a requisição; a fila cheia
//     descarta e conta (nitrous_acesso_log_descartes_total).
//
// O que a trilha NUNCA guarda: valor de campo, conteúdo do registro lido, texto digitado pela pessoa, e-mail, documento ou IP inteiro.
// Só ids, contagens, códigos, o hash dos filtros e o IP mascarado. Evento.validar recusa o que fugir disso.
package acessolog
