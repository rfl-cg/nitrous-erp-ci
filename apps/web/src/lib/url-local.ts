/** Núcleo puro (sem React e sem DOM) da URL local de um Blob: cria uma vez e revoga uma vez. `fabrica` é o `URL` do navegador (ou um falso nos testes). */
export type FabricaUrl = { createObjectURL: (b: Blob) => string; revokeObjectURL: (u: string) => void };

export function criarUrlLocal(blob: Blob | null | undefined, fabrica: FabricaUrl): { url: string | null; liberar: () => void } {
  const url = blob ? fabrica.createObjectURL(blob) : null;
  let livre = false;
  return {
    url,
    liberar: () => {
      if (livre || !url) return;
      livre = true;
      fabrica.revokeObjectURL(url);
    },
  };
}
