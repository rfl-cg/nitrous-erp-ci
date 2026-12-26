import { api } from "./session";
import { normalizarCEP, type ConsultaCEP } from "./consulta-cep-mapa";
import { cepCompleto, cepSaiu } from "./auto-consulta";
import { useAutoConsulta } from "./useAutoConsulta";
import { digits } from "./format";

export type { ConsultaCEP } from "./consulta-cep-mapa";

/**
 * Consulta de CEP: o único ponto do web que chama `/consultas/cep/{cep}` (TD-02b). Quem chama valida o tamanho e decide
 * o que fazer com a falha; o mapeamento puro fica em `consulta-cep-mapa.ts`.
 */
/** Busca o CEP (só os dígitos) e devolve o endereço normalizado. Lança `ApiError` se não achar ou se falhar. */
export async function consultarCEP(cep: string, signal?: AbortSignal): Promise<ConsultaCEP> {
  return normalizarCEP(await api.call(api.client.GET("/consultas/cep/{cep}", { params: { path: { cep: digits(cep) } }, signal })));
}

/**
 * O CEP que se consulta sozinho quando fica com 8 números (CNPJ-62): `digitou(cep, campo)` no onChange. Cada `campo` (um endereço da lista)
 * tem a sua ordem. Quem recebe em `aoAchar` preenche com `preencher`, para não escrever por cima do que a pessoa digitou.
 */
export function useCepAuto(o: { aoAchar: (r: ConsultaCEP, cep: string, campo: string) => void; aoFalhar?: (erro: unknown, cep: string, campo: string) => void; aoSair?: (campo: string) => void }) {
  return useAutoConsulta<ConsultaCEP>({ ...o, completo: cepCompleto, saiu: cepSaiu, buscar: consultarCEP });
}
