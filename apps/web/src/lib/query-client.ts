// O QueryClient do app, num módulo à parte para que o roteador (beforeLoad) leia a mesma cache que as telas (ex.: o «quem sou eu»).
import { MutationCache, QueryCache, QueryClient } from "@tanstack/react-query";
import { statusDe } from "./erro.ts";
import { ehQuedaDeRede, lerRede, marcarFalha, marcarOk } from "./offline/rede.ts";

// ROB-22: o estado de rede (e a faixa «Sem conexão» da casca) também acompanha as buscas e gravações comuns, não só as do Modo vendedor.
const aoFalhar = (e: unknown) => {
  if (ehQuedaDeRede(e)) marcarFalha();
};
const aoDarCerto = () => {
  if (!lerRede().online) marcarOk();
};

// Repete uma vez só o que não é resposta da API (rede, erro de código); a resposta da API não muda ao repetir (DUP-85: `statusDe`).
// TEST-22: exportado para o teste de unidade; mesmo comportamento de antes.
export const tentarConsultaDeNovo = (n: number, e: unknown) => n < 1 && statusDe(e) === undefined;

export const qc = new QueryClient({
  queryCache: new QueryCache({ onError: aoFalhar, onSuccess: aoDarCerto }),
  mutationCache: new MutationCache({ onError: aoFalhar, onSuccess: aoDarCerto }),
  defaultOptions: {
    queries: { staleTime: 15_000, retry: tentarConsultaDeNovo, refetchOnWindowFocus: false },
  },
});

/**
 * Opções da consulta que um aviso de opções abre só para si (os `Erro…` de cada módulo): observar não refaz a leitura que falhou.
 * Sem isto, o aviso que monta depois da falha (bloco que espera o «quem sou eu», por exemplo) disparava a leitura de novo e
 * apagava o próprio erro. Quem tenta de novo é a pessoa, pelo botão (ou a tela, pela consulta dela).
 */
export const SO_AVISA = { retryOnMount: false } as const;
/**
 * `enabled: false` segura a consulta até a tela ter o que a chave pede (a loja do «quem sou eu»): sem isso a primeira leitura sai sem
 * `loja_id`, a segunda com ele, e um erro da primeira some quando a chave troca (o aviso de «não carregou» nunca aparece).
 */
export type OpcoesAviso = { retryOnMount?: boolean; enabled?: boolean };
