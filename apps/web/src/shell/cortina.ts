// TROCA-LOJA-62: a «cortina laranja» aprovada pelo Rafael (prévia de 25/12/2026, opção 2). DOM puro, direto no <body>:
// continua de pé quando a tela que a abriu desmonta (trocar de empresa recomeça tudo) e fica fora do pacote inicial.
// Quem abre é o troca.ts, só depois de o servidor aceitar a troca. É enfeite: quem cuida dos dados é o troca.ts.
import "./cortina.css";

/** 74% de 1,7 s: daqui em diante a cortina pode sair. */
const SAI_EM = 1258;
/** Com os dados atrasados ela ainda espera, no máximo até aqui (2,5 s contando a saída). */
const TETO = 2058;
const SAIDA = 442;

const LOJA = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" aria-hidden="true"><path d="M4 10v9h16v-9M3 9l2-5h14l2 5a3 3 0 0 1-6 0 3 3 0 0 1-6 0 3 3 0 0 1-6 0Z"/></svg>';

let fecharAtual: ((jaTemOutra?: boolean) => void) | undefined;

export function abrirCortina({ alvo, nome, pronto, retorno }: {
  alvo: "loja" | "empresa";
  nome: string;
  /** Os dados novos chegaram (ou falharam): a cortina não precisa esperar mais. */
  pronto: Promise<unknown>;
  retorno?: () => HTMLElement | null;
}) {
  fecharAtual?.(true); // a última troca vale: nunca duas cortinas, nem dois avisos
  const frase = `Agora você está na ${alvo}`;
  const raiz = document.createElement("div");
  raiz.className = "cortina";
  const pano = document.createElement("div");
  pano.className = "cortina-pano";
  pano.dataset.testid = "cortina-troca";
  pano.setAttribute("aria-hidden", "true"); // o leitor de tela recebe uma frase só, a do aviso abaixo
  pano.innerHTML = `${LOJA}<p></p><span class="cortina-mascara"><b></b></span>`;
  pano.querySelector("p")!.textContent = frase;
  const forte = pano.querySelector("b")!;
  forte.textContent = nome;
  forte.translate = false; // nome próprio: o tradutor do navegador não mexe
  if (nome.length > 24) forte.classList.add(nome.length > 60 ? "muito-longo" : "longo"); // letra menor: cabe sem cortar
  const aviso = document.createElement("span");
  aviso.className = "sr-only";
  aviso.setAttribute("role", "status");
  raiz.append(pano, aviso);
  document.body.append(raiz);
  // a região precisa existir antes do texto para ser anunciada
  setTimeout(() => { aviso.textContent = `${frase} ${nome}`; }, 60);

  // o foco só volta com a cortina fechada (e só se ficou perdido): antes, um Enter abriria o menu por baixo
  const devolverFoco = () => {
    if (!document.activeElement || document.activeElement === document.body) retorno?.()?.focus({ preventScroll: true });
  };
  let chegou = false;
  let venceu = false;
  let saindo = false;
  const timers: number[] = [];
  const fechar = (jaTemOutra?: boolean) => {
    if (fecharAtual !== fechar) return;
    fecharAtual = undefined;
    timers.forEach(clearTimeout);
    window.removeEventListener("keydown", tecla, true);
    window.removeEventListener("keyup", tecla, true);
    document.removeEventListener("visibilitychange", escondida);
    pano.remove();
    if (jaTemOutra) return raiz.remove();
    devolverFoco();
    setTimeout(() => raiz.remove(), 1000); // o aviso termina de ser lido
  };
  const sair = () => {
    if (saindo || fecharAtual !== fechar) return;
    saindo = true;
    pano.classList.add("sai");
    timers.push(window.setTimeout(() => fechar(), SAIDA));
  };
  // Esc fecha; Enter e Espaço não acionam o que está coberto (o Tab segue livre: nada prende o foco)
  const tecla = (e: KeyboardEvent) => {
    if (e.key !== "Escape" && e.key !== "Enter" && e.key !== " ") return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.key === "Escape" && e.type === "keydown") fechar();
  };
  const tocada = () => fechar();
  const escondida = () => { if (document.hidden) fechar(); };
  fecharAtual = fechar;
  window.addEventListener("keydown", tecla, true);
  window.addEventListener("keyup", tecla, true);
  document.addEventListener("visibilitychange", escondida);
  pano.addEventListener("click", tocada);
  timers.push(window.setTimeout(() => { venceu = true; if (chegou) sair(); }, SAI_EM), window.setTimeout(sair, TETO));
  const chegaram = () => { chegou = true; if (venceu) sair(); };
  void pronto.then(chegaram, chegaram);
}
