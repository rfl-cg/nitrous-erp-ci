import { useRef, useState } from "react";
import { api } from "./session";
import { normalizarCEP, type ConsultaCEP } from "./consulta-cep-mapa";
import { digits } from "./format";

export type { ConsultaCEP } from "./consulta-cep-mapa";

/**
 * Consulta de CEP: o único ponto do web que chama `/consultas/cep/{cep}` (TD-02b). Quem chama valida o tamanho e decide
 * o que fazer com a falha; o mapeamento puro fica em `consulta-cep-mapa.ts`.
 */
/** Busca o CEP (só os dígitos) e devolve o endereço normalizado. Lança `ApiError` se não achar ou se falhar. */
export async function consultarCEP(cep: string): Promise<ConsultaCEP> {
  return normalizarCEP(await api.call(api.client.GET("/consultas/cep/{cep}", { params: { path: { cep: digits(cep) } } })));
}

export type ResultadoCEP = { dados?: ConsultaCEP; erro?: unknown; obsoleta?: boolean };

/**
 * Gancho da consulta de CEP (TD-04), irmão de `useConsultaCNPJ`: `buscar` devolve `{dados}` ou `{erro}` (o erro cru, para cada tela
 * escolher entre avisar, calar ou usar `msgFalhaCEP`) e nunca lança. Resposta de uma consulta que já foi superada por outra mais nova
 * volta como `{obsoleta: true}`: quem chama ignora, e o endereço da consulta antiga não sobrescreve o da mais nova nem o que a pessoa digitou.
 */
export function useConsultaCEP() {
  const [buscando, setBuscando] = useState(false);
  const ultima = useRef(0);
  const buscar = async (cep: string): Promise<ResultadoCEP> => {
    const minha = ++ultima.current;
    setBuscando(true);
    try {
      const dados = await consultarCEP(cep);
      return minha === ultima.current ? { dados } : { obsoleta: true };
    } catch (erro) {
      return minha === ultima.current ? { erro } : { obsoleta: true };
    } finally {
      if (minha === ultima.current) setBuscando(false);
    }
  };
  return { buscando, buscar };
}
