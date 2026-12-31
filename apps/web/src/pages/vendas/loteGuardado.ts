// Id do lote de notas em andamento, guardado neste navegador (a lista e a janela do lote leem a mesma chave).
// Módulo pequeno e sem lazy: a lista o usa sem baixar a janela do lote.
import { apagar, gravar, ler } from "../../lib/armazenamento";

export const CHAVE_LOTE_NOTAS = "nitrous.lote-notas";

export const lerLoteGuardado = (): string | null => ler("local", CHAVE_LOTE_NOTAS);

/** Sem armazenamento, o lote continua no servidor. */
export const guardarLote = (id: string | null) => {
  if (id) gravar("local", CHAVE_LOTE_NOTAS, id);
  else apagar("local", CHAVE_LOTE_NOTAS);
};
