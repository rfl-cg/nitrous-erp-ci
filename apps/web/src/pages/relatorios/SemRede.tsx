// Consulta parada por falta de conexão e sem dado guardado: não é lista vazia nem «não encontrado». No celular a tela diz isso e
// oferece «Tentar novamente»; no computador segue carregando, e a consulta retoma sozinha quando a conexão volta.
import { useModoUI } from "../../shell/modo-ui";
import { Spinner } from "../../ui/ui";
import { EstadoSemConexao14b } from "../financeiro/celular/comum-14b";

export const semRede = (q: { isPaused: boolean; data: unknown }) => q.isPaused && q.data === undefined;

export function SemRede({ q }: { q: { refetch: () => unknown } }) {
  return useModoUI() === "celular" ? <EstadoSemConexao14b aoTentar={() => void q.refetch()} /> : <Spinner />;
}
