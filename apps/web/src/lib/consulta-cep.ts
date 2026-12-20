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
