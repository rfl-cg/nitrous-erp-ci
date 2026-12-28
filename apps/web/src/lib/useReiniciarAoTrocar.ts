import { useEffect, useLayoutEffect } from "react";

// DUP-240/DUP-242: telas e modais zeravam estado (filtros, busca, página, seleção, linha aberta, campos de um formulário) ao trocar de cadastro,
// de loja, de item ou ao abrir, cada uma com o seu `useEffect`. `reiniciar` roda quando a chave muda (e na primeira montagem, como o efeito
// de antes); a ordem dos `set` é a de quem chama. A chave é um valor só ou uma lista de valores (`[filtro, q, conta]`): cada parte é
// comparada com `Object.is`, como as dependências do `useEffect`, então a lista pode ser recriada a cada render. O tamanho da lista não muda entre renders.
export function depsDaChave(chave: unknown): readonly unknown[] {
  return Array.isArray(chave) ? chave : [chave];
}

export function useReiniciarAoTrocar(chave: unknown, reiniciar: () => void) {
  // eslint-disable-next-line react-hooks/exhaustive-deps -- só a chave dispara, como o efeito que isto substitui
  useEffect(reiniciar, depsDaChave(chave));
}

// UX-04: o mesmo reinício, mas num efeito de layout: roda antes dos efeitos dos filhos (como o menu de visões salvas, que aplica a
// visão padrão ao abrir a lista). Com `useEffect` o reinício vinha depois e apagava a visão recém-aplicada.
export function useReiniciarAoTrocarAntes(chave: unknown, reiniciar: () => void) {
  // eslint-disable-next-line react-hooks/exhaustive-deps -- só a chave dispara, como em useReiniciarAoTrocar
  useLayoutEffect(reiniciar, depsDaChave(chave));
}
