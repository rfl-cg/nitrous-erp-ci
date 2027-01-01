// CO-05: liga a máquina de estados (maquina.ts) às peças de voz (provedor.ts) e ao pipeline do assistente. Sem React: a tela só assina
// as mudanças. O texto de cada fala segue pelo MESMO caminho do chat (`processar`), então comandos locais, «confirmo» e alçadas valem igual.
import type { Cartao } from "../Cartoes";
import { ehConfirmacaoFalada, ehEco, ehRuido, estadoInicial, falaDaResposta, frasesDe, passo, type Efeito, type Estado, type Evento } from "./maquina";
import type { Provedor } from "./provedor";

export type Turno = { fala: string; cartoes: Cartao[]; semIA?: boolean };

export type OpcoesLigacao = {
  provedor: Provedor;
  estado: Parameters<typeof estadoInicial>[0];
  /** Texto dito → resposta (chat do assistente). */
  processar: (texto: string) => Promise<Turno>;
  aoMudar: (e: Estado) => void;
  aoTurno: (t: Turno) => void;
  aoNivel: (n: number) => void;
  /** Relógio (ms); os testes injetam o deles. */
  agora?: () => number;
};

/** Depois que a voz do aparelho acaba, o reconhecedor ainda pode entregar um final com o eco dela. */
export const JANELA_ECO_MS = 1500;
/** Servidor: o nível do microfone tem de se manter assim para valer como «falar por cima» (o eco curto não passa). */
export const BARGE_SUSTENTADO_MS = 300;
const NIVEL_BARGE = 0.36;
/** Freio de custo: teto de respostas de IA por ligação e de falhas seguidas antes de silenciar sozinha. */
export const MAX_TURNOS_IA = 15;
export const MAX_FALHAS = 3;

class LimiteDaLigacao extends Error {}

const MENSAGENS: Record<string, string> = {
  permissao: "Sem permissão para usar o microfone. Libere nas configurações do navegador e toque em «Mudo» para retomar.",
  rede: "A voz exige conexão com a internet. Toque em «Mudo» para tentar novamente.",
  outro: "Não foi possível captar o áudio do microfone. Toque em «Mudo» para tentar novamente.",
};

export function criarLigacao(o: OpcoesLigacao) {
  let s = estadoInicial(o.estado);
  let falandoAgora = "";
  let vivo = true;
  const agora = o.agora ?? (() => Date.now());
  let ultimaFalada = "";
  let fimFalaTs = -Infinity; // quando a voz do aparelho acabou (ou foi cortada)
  let turnosIA = 0;
  let falhasSeguidas = 0;
  let acimaDesde = 0;

  const textoFalado = () => [ultimaFalada, falandoAgora, ...s.fila].join(" ");
  const emJanelaEco = () => agora() - fimFalaTs < JANELA_ECO_MS;
  /** Eco da própria voz: enquanto fala, ou logo depois dela (final atrasado, inclusive um «confirmo» solto lido do próprio «diga confirmo»). */
  const eco = (texto: string, final: boolean) => {
    if (s.fase === "falando") return ehEco(texto, textoFalado());
    if (!emJanelaEco()) return false;
    return ehEco(texto, textoFalado()) || (final && ehConfirmacaoFalada(texto));
  };

  const despachar = (e: Evento) => {
    if (!vivo) return;
    const r = passo(s, e);
    s = r.estado;
    o.aoMudar(s);
    r.efeitos.forEach(executar);
  };

  const descartaEco = () => { if (s.fase !== "falando") despachar({ t: "eco" }); };

  const escutar = () =>
    void o.provedor.escuta.iniciar({
      // falando: «falar por cima» vem do primeiro parcial (navegador) ou do nível sustentado do microfone (servidor), nunca do primeiro ruído
      aoFala: () => { if (s.fase !== "falando") despachar({ t: "fala-inicio" }); },
      aoParcial: (texto) => { if (eco(texto, false)) return descartaEco(); despachar({ t: "parcial", texto }); },
      aoFinal: (texto) => {
        if (eco(texto, true)) return descartaEco();
        if (ehRuido(texto)) return;
        despachar({ t: "final", texto });
      },
      aoErro: (m) => { despachar({ t: "falha", mensagem: MENSAGENS[m] ?? MENSAGENS.outro! }); despachar({ t: "mudo", valor: true }); },
      aoNivel: (n) => {
        o.aoNivel(n);
        // servidor: só há «fala por cima» com o microfone alto por ~300 ms seguidos enquanto o assistente fala
        if (o.provedor.escuta.tipo !== "servidor" || s.fase !== "falando") { acimaDesde = 0; return; }
        if (n < NIVEL_BARGE) { acimaDesde = 0; return; }
        if (!acimaDesde) acimaDesde = agora();
        else if (agora() - acimaDesde >= BARGE_SUSTENTADO_MS) { acimaDesde = 0; despachar({ t: "fala-inicio" }); }
      },
    });

  const aoResponder = (t: Turno) => {
    falhasSeguidas = 0;
    if (!t.semIA) turnosIA++;
    o.aoTurno(t);
    const confirmacao = t.cartoes.some((c) => c.tipo === "confirmacao");
    const sucesso = t.cartoes.find((c) => c.tipo === "sucesso");
    const frases = frasesDe(falaDaResposta(t.fala, { cartoes: t.cartoes.length, confirmacao }));
    despachar({
      t: "resposta", frases, cartoes: t.cartoes.length, confirmacao,
      feito: sucesso ? { texto: [sucesso.titulo, sucesso.texto].filter(Boolean).join(" · "), link: sucesso.link ?? undefined } : undefined,
    });
  };
  const aoFalhar = (e: unknown) => {
    despachar({ t: "falha", mensagem: e instanceof Error && e.message ? e.message : "Não foi possível responder agora." });
    if (e instanceof LimiteDaLigacao) return despachar({ t: "mudo", valor: true });
    if (++falhasSeguidas >= MAX_FALHAS) {
      despachar({ t: "falha", mensagem: "Várias falhas seguidas: o microfone foi desativado. Toque em «Mudo» para tentar novamente." });
      falhasSeguidas = 0;
      despachar({ t: "mudo", valor: true });
    }
  };
  /** Todo texto da ligação passa aqui: depois do teto de respostas de IA, não segue mais (o microfone desliga e avisa). */
  const processar = (texto: string): Promise<Turno> =>
    turnosIA >= MAX_TURNOS_IA
      ? Promise.reject(new LimiteDaLigacao(`Esta ligação atingiu ${MAX_TURNOS_IA} respostas da IA. O microfone foi desativado para evitar consumo desnecessário; encerre e inicie uma nova ligação para continuar.`))
      : o.processar(texto);

  function executar(f: Efeito) {
    switch (f.tipo) {
      case "enviar": processar(f.texto).then(aoResponder, aoFalhar); break;
      case "falar":
        if (falandoAgora) ultimaFalada = (ultimaFalada + " " + falandoAgora).slice(-800);
        falandoAgora = f.frase; fimFalaTs = Infinity;
        o.provedor.fala.falar(f.frase, () => { fimFalaTs = agora(); despachar({ t: "frase-fim" }); });
        break;
      case "parar-fala":
        if (falandoAgora) ultimaFalada = (ultimaFalada + " " + falandoAgora).slice(-800);
        // só abre a janela do eco se a voz ainda tocava (`Infinity`): o «mudo» com a fala já terminada não pode descartar o «confirmo» dito ao voltar
        if (fimFalaTs === Infinity) fimFalaTs = agora();
        falandoAgora = ""; o.provedor.fala.parar(); break;
      case "escutar": escutar(); break;
      case "parar-escuta": o.provedor.escuta.parar(); break;
      case "encerrar": break;
    }
  }

  return {
    estado: () => s,
    despachar,
    /** Um toque num cartão durante a ligação: o resultado entra como resposta. */
    toque(p: Promise<Turno>) { despachar({ t: "toque" }); p.then(aoResponder, aoFalhar); },
    /** Texto digitado (ou botão que manda uma frase pronta) durante a ligação: segue como um turno, mesmo com a voz falando. */
    digitado(texto: string) { despachar({ t: "toque", texto }); processar(texto).then(aoResponder, aoFalhar); },
    iniciar() { o.aoMudar(s); if (s.fase !== "pausa") escutar(); },
    encerrar() { despachar({ t: "desligar" }); vivo = false; },
  };
}
