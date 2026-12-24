// O ciclo do motor do Modo vendedor, sem React: aprende, sobe a fila e agenda a próxima rodada. Com a sessão recusada (`parado`) não faz
// nada nem agenda: a fila parada teria um item «na hora» para sempre e o ciclo rodaria a cada segundo.
export type DepsCiclo = {
  parado: () => boolean;
  online: () => boolean;
  aprender: () => Promise<unknown>;
  processar: () => Promise<unknown>;
  /** Quando a fila volta a ter o que tentar (ms), ou null. */
  proxima: () => Promise<number | null>;
  aCadaMs: number;
};

export function criarCiclo(d: DepsCiclo) {
  let vivo = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const segue = () => vivo && !d.parado();
  const rodar = async (): Promise<void> => {
    if (timer) clearTimeout(timer);
    if (!segue()) return;
    if (d.online()) {
      await d.aprender();
      // trocou de pessoa ou de loja enquanto aprendia (o enviador de agora não serve à fila deste), ou a sessão foi recusada
      if (!segue()) return;
      // melhor-esforço: nada sai da fila antes de o servidor confirmar, então um erro inesperado aqui não perde item; o contador «na fila» do topo segue mostrando os pendentes e a próxima rodada tenta de novo
      await d.processar().catch(() => undefined);
    }
    if (!segue()) return;
    // a fila pode ter ficado esperando o recuo: acorda na hora certa (e no máximo em 5 min, para o delta)
    // melhor-esforço: só agenda a próxima rodada; se não conseguiu ler a fila, volta ao ritmo de 5 min
    const proxima = await d.proxima().catch(() => null);
    if (!segue()) return;
    timer = setTimeout(() => void rodar(), proxima ? Math.min(d.aCadaMs, Math.max(1_000, proxima - Date.now())) : d.aCadaMs);
  };
  return {
    rodar,
    /** Entrou item novo: tenta subir já. */
    novo(): void {
      // melhor-esforço: o item já está gravado na fila (o `enfileirar` só avisa depois de guardar); se esta tentativa imediata falhar, o contador do topo mostra o pendente e a próxima rodada tenta
      if (segue() && d.online()) void d.processar().catch(() => undefined);
    },
    parar(): void {
      vivo = false;
      if (timer) clearTimeout(timer);
    },
  };
}
