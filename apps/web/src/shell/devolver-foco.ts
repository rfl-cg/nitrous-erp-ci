// Navegar para uma rota ainda carregando esconde o cabeçalho (Suspense) e tira o foco do botão:
// reafirma o foco até ele ficar estável (ou por ~8 s), enquanto ninguém mais o tomou. Devolve o cancelamento.
/** `camada` é o seletor do que acabou de fechar: o foco que ficou lá dentro ainda conta como livre. */
export function devolverFoco(botao: HTMLElement | null, camada: string): () => void {
  let quadros = 480;
  let estavel = 0;
  let raf = 0;
  const passo = () => {
    const f = document.activeElement;
    const livre = !f || f === document.body || f === botao || !!f?.closest(camada);
    if (!botao || !livre || --quadros <= 0 || estavel >= 30) return; // o foco já foi para outro lugar (campo da página, por exemplo)
    if (f !== botao && botao.offsetParent !== null) botao.focus();
    estavel = document.activeElement === botao ? estavel + 1 : 0;
    raf = requestAnimationFrame(passo);
  };
  passo();
  return () => cancelAnimationFrame(raf);
}
