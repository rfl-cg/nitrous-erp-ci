// TEST-92: o servidor de verdade das duas sincronizações do campo. Fica à parte de `catalogo.ts` e `clientes.ts` porque `../session`
// puxa o app inteiro e o teste de unidade (Node) não carrega isso: eles recebem o `buscar` por parâmetro, e só quem sincroniza com o
// servidor (o motor e a fila do campo) importa este arquivo. Nenhum comportamento mudou: é a mesma chamada que era o `buscarPadrao`.
import { api } from "../session";
import { sincronizarCatalogo, type ConsultaCatalogo, type RespostaCatalogo, type ResultadoSync } from "./catalogo";
import { sincronizarClientes, type ConsultaClientes, type RespostaClientes } from "./clientes";
import type { Escopo } from "./armazem";

export const buscarCatalogo = (q: ConsultaCatalogo): Promise<RespostaCatalogo> => api.call(api.client.GET("/campo/catalogo", { params: { query: q } }));
export const buscarClientes = (q: ConsultaClientes): Promise<RespostaClientes> => api.call(api.client.GET("/campo/clientes", { params: { query: q } }));

/** `sincronizarCatalogo` contra o servidor (`GET /campo/catalogo`). */
export const sincronizarCatalogoDoServidor = (e: Escopo): Promise<ResultadoSync> => sincronizarCatalogo(e, buscarCatalogo);
/** `sincronizarClientes` contra o servidor (`GET /campo/clientes`). */
export const sincronizarClientesDoServidor = (e: Escopo, funcionarioId: string | undefined): Promise<number> => sincronizarClientes(e, funcionarioId, buscarClientes);
