/** Estado de uma ação em andamento; vale entre renderizações (um `ref` no gancho). */
export type GuardaAcao = { emAndamento: boolean };

export type OpcoesAcaoUnica = {
  /** Chamado com `true` ao começar e com `false` ao terminar (o estado `ocupado` do botão). */
  aoMudar: (ocupado: boolean) => void;
  /** `false` depois de desmontar: o estado não é gravado numa tela que já saiu. */
  montado?: () => boolean;
};

/**
 * ROB-84: núcleo do `useAcaoUnica` (`ui/useAcaoUnica.ts`), sem React, para o teste de node (o mesmo desenho do `exportarUmaVez`).
 * Uma chamada enquanto a anterior roda é ignorada (devolve `false`): a `guarda` é um objeto lido na hora, então vale também para o
 * duplo clique no mesmo instante, antes de o botão ficar `disabled` no re-render. A guarda sempre é liberada no fim, também quando
 * a ação falha, e o erro é propagado (quem chama continua com o `catch` e o aviso de hoje). Devolve `true` quando a ação rodou.
 */
export async function rodarUmaVez(guarda: GuardaAcao, acao: () => Promise<void>, { aoMudar, montado = () => true }: OpcoesAcaoUnica): Promise<boolean> {
  if (guarda.emAndamento) return false;
  guarda.emAndamento = true;
  aoMudar(true);
  try {
    await acao();
  } finally {
    guarda.emAndamento = false;
    if (montado()) aoMudar(false);
  }
  return true;
}
