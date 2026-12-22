import { useRef, useState } from "react";
import { api } from "./session";
import { criarSequenciaCEP, normalizarCEP, type ConsultaCEP } from "./consulta-cep-mapa";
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
 * DA MESMA `chave` volta como `{obsoleta: true}`: quem chama ignora, e o endereço da consulta antiga não sobrescreve o da mais nova.
 * A `chave` separa campos que consultam ao mesmo tempo (cada endereço do cadastro de pessoa usa a sua); sem ela, é um campo só.
 * Quem preenche só se o campo ainda estiver vazio (como `buscarCEP` da pessoa) já protege o que a pessoa digitou; o gancho não vê o campo.
 */
export function useConsultaCEP() {
  const [emVoo, setEmVoo] = useState(0);
  const sequencia = useRef(criarSequenciaCEP());
  const buscar = async (cep: string, chave = ""): Promise<ResultadoCEP> => {
    const minha = sequencia.current.abrir(chave);
    setEmVoo((n) => n + 1);
    try {
      const dados = await consultarCEP(cep);
      return sequencia.current.atual(chave, minha) ? { dados } : { obsoleta: true };
    } catch (erro) {
      return sequencia.current.atual(chave, minha) ? { erro } : { obsoleta: true };
    } finally {
      setEmVoo((n) => n - 1);
    }
  };
  return { buscando: emVoo > 0, buscar };
}
