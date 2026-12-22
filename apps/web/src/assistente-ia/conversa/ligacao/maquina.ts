// CO-05: máquina de estados PURA do modo ligação (design/modo-ligacao-preview.html). Sem React e sem navegador: recebe eventos
// (fala detectada, texto final, resposta, frase falada, mudo, rede, desligar) e devolve o novo estado + os efeitos que o motor executa.
// Assim a regra de «falar por cima», «confirmo» e pausa fica testável sem microfone (e2e/tests/unit-ligacao.spec.ts).
// O áudio nunca passa por aqui: só texto.

export type Fase = "ouvindo" | "usuario" | "pensando" | "falando" | "pausa" | "encerrada";

export type Feito = { texto: string; link?: string };

export type Legenda = { quem: "eu" | "ia"; texto: string; cortada?: boolean } | null;

export type Resumo = {
  turnos: number;
  interrupcoes: number;
  feitos: Feito[];
  cartoes: number;
};

export type Estado = {
  fase: Fase;
  mudo: boolean;
  /** O mudo veio da própria ligação (aba escondida), não de um toque: aparece como «Em pausa». */
  autoMudo: boolean;
  offline: boolean;
  /** Falar por cima interrompe a voz do assistente. */
  bargeIn: boolean;
  /** O aparelho tem voz para ler as respostas; sem ela a ligação segue só com legendas. */
  falar: boolean;
  parcial: string;
  legenda: Legenda;
  fila: string[];
  falando: string;
  /** O que a pessoa disse enquanto o assistente ainda pensava: segue assim que a resposta chega. */
  pendente: string;
  /** Há um cartão «Gerar orçamento» esperando: só «confirmo» (ou o toque) grava. */
  aguardaConfirmacao: boolean;
  interrompeu: boolean;
  erro: string;
  resumo: Resumo;
};

export type Evento =
  | { t: "fala-inicio" }
  | { t: "parcial"; texto: string }
  | { t: "final"; texto: string }
  /** Descartou um eco da própria voz fora da fala: se a detecção de voz já tinha passado a «usuário», volta a ouvir. */
  | { t: "eco" }
  /** Toque num cartão durante a ligação: vira um turno como a fala. */
  | { t: "toque"; texto?: string }
  | { t: "resposta"; frases: string[]; cartoes: number; confirmacao: boolean; feito?: Feito }
  | { t: "frase-fim" }
  | { t: "falha"; mensagem: string }
  | { t: "mudo"; valor: boolean; auto?: boolean }
  | { t: "rede"; online: boolean }
  | { t: "config"; bargeIn?: boolean; falar?: boolean }
  | { t: "desligar" };

export type Efeito =
  | { tipo: "enviar"; texto: string }
  | { tipo: "falar"; frase: string }
  | { tipo: "parar-fala" }
  | { tipo: "escutar" }
  | { tipo: "parar-escuta" }
  | { tipo: "encerrar" };

export const estadoInicial = (o: { bargeIn?: boolean; falar?: boolean; online?: boolean } = {}): Estado => ({
  fase: o.online === false ? "pausa" : "ouvindo",
  mudo: false,
  autoMudo: false,
  offline: o.online === false,
  bargeIn: o.bargeIn ?? true,
  falar: o.falar ?? true,
  parcial: "",
  legenda: null,
  fila: [],
  falando: "",
  pendente: "",
  aguardaConfirmacao: false,
  interrompeu: false,
  erro: "",
  resumo: { turnos: 0, interrupcoes: 0, feitos: [], cartoes: 0 },
});

type Passo = { estado: Estado; efeitos: Efeito[] };
const sem = (estado: Estado): Passo => ({ estado, efeitos: [] });

const emPausa = (e: Estado) => e.mudo || e.offline;

/** Quebra a resposta em frases curtas para a voz do aparelho falar uma por vez (e poder ser interrompida entre elas). */
export function frasesDe(texto: string, max = 160): string[] {
  const limpo = texto.replace(/\s+/g, " ").trim();
  if (!limpo) return [];
  const brutas = limpo.match(/[^.!?;:]+[.!?;:]*(\s|$)/g)?.map((s) => s.trim()).filter(Boolean) ?? [limpo];
  const out: string[] = [];
  for (const f of brutas) {
    if (f.length <= max) {
      // frases minúsculas («Ok.», «Pronto.») grudam na seguinte para a voz não picotar
      if (out.length && out[out.length - 1]!.length < 12) out[out.length - 1] += " " + f;
      else out.push(f);
      continue;
    }
    // frase longa sem pontuação: corta em vírgula ou no espaço mais próximo do limite
    let resto = f;
    while (resto.length > max) {
      let i = resto.lastIndexOf(",", max);
      if (i < 30) i = resto.lastIndexOf(" ", max);
      if (i < 1) i = max;
      out.push(resto.slice(0, i + 1).trim());
      resto = resto.slice(i + 1).trim();
    }
    if (resto) out.push(resto);
  }
  return out;
}

const norm = (s: string) => s.toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/[^a-z0-9 ]/g, " ").replace(/\s+/g, " ").trim();

/**
 * A voz do aparelho pode voltar pelo microfone (eco). O reconhecimento parcial que cabe no que o assistente está falando
 * não conta como a pessoa falando por cima.
 */
export function ehEco(parcial: string, frase: string): boolean {
  const p = norm(parcial);
  const f = norm(frase);
  if (!p || !f) return false;
  if (f.includes(p)) return true;
  const palavras = p.split(" ");
  const ouvidas = palavras.filter((w) => w.length > 2 && f.includes(w)).length;
  const longas = palavras.filter((w) => w.length > 2).length;
  return longas > 0 && ouvidas / longas >= 0.8;
}

/** Palavras que encerram o assunto por voz; a máquina só sinaliza, quem grava é o servidor (mesma confirmação da tela). */
export const ehConfirmacaoFalada = (texto: string) => /^(sim[, ]+)?(pode )?confirm(o|a|ar)( sim)?$/.test(norm(texto));

/** Comandos curtos que valem mesmo sendo uma palavra só (o resto de 1 palavra ou menos de 3 letras é ruído e não gasta IA). */
export const ehComandoCurto = (texto: string) =>
  ehConfirmacaoFalada(texto) || /^(sim|nao|cancela|cancelar|desfaz|desfazer|voltar|pronto|limpar|fechar|finalizar|remover|apagar|ok)$/.test(norm(texto));

/** Reconhecimento solto («é», «hã», uma sílaba) não vira turno: cada turno pode custar IA. */
export const ehRuido = (texto: string) => {
  const t = norm(texto);
  if (ehComandoCurto(texto)) return false;
  return t.length < 3 || t.split(" ").length < 2;
};

function falaDoUsuario(s: Estado): Passo {
  if (s.fase === "ouvindo") return sem({ ...s, fase: "usuario" });
  if (s.fase === "falando" && s.bargeIn) {
    return {
      estado: {
        ...s,
        fase: "usuario",
        fila: [],
        falando: "",
        interrompeu: true,
        legenda: s.legenda?.quem === "ia" ? { ...s.legenda, cortada: true } : s.legenda,
        resumo: { ...s.resumo, interrupcoes: s.resumo.interrupcoes + 1 },
      },
      efeitos: [{ tipo: "parar-fala" }],
    };
  }
  return sem(s);
}

export function passo(s: Estado, e: Evento): Passo {
  if (s.fase === "encerrada") return sem(s);
  switch (e.t) {
    case "fala-inicio":
      return falaDoUsuario(s);
    case "eco":
      return s.fase === "usuario" ? sem({ ...s, fase: "ouvindo", parcial: "" }) : sem(s);
    case "parcial": {
      const p = falaDoUsuario(s);
      const ativo = p.estado.fase === "usuario";
      return { ...p, estado: ativo ? { ...p.estado, parcial: e.texto, legenda: { quem: "eu", texto: e.texto } } : p.estado };
    }
    case "final": {
      const texto = e.texto.trim();
      if (!texto || emPausa(s)) return sem(s);
      if (s.fase === "pensando") return sem({ ...s, pendente: (s.pendente + " " + texto).trim() });
      const p = falaDoUsuario(s);
      if (p.estado.fase !== "usuario") return sem(s); // falando sem «falar por cima»: o que se ouviu é eco ou conversa ao lado
      return {
        estado: { ...p.estado, fase: "pensando", parcial: "", legenda: { quem: "eu", texto }, erro: "", resumo: { ...p.estado.resumo, turnos: p.estado.resumo.turnos + 1 } },
        efeitos: [...p.efeitos, { tipo: "enviar", texto }],
      };
    }
    case "toque": {
      if (emPausa(s) || s.fase === "pensando") return sem(s);
      const parar: Efeito[] = s.fase === "falando" ? [{ tipo: "parar-fala" }] : [];
      return {
        estado: { ...s, fase: "pensando", fila: [], falando: "", parcial: "", erro: "", legenda: e.texto ? { quem: "eu", texto: e.texto } : s.legenda, resumo: { ...s.resumo, turnos: s.resumo.turnos + 1 } },
        efeitos: parar,
      };
    }
    case "resposta": {
      const resumo: Resumo = { ...s.resumo, cartoes: s.resumo.cartoes + e.cartoes, feitos: e.feito ? [...s.resumo.feitos, e.feito] : s.resumo.feitos };
      const base: Estado = { ...s, resumo, aguardaConfirmacao: e.confirmacao && !e.feito, legenda: e.frases.length ? { quem: "ia", texto: e.frases.join(" ") } : s.legenda, interrompeu: false };
      if (s.fase !== "pensando") return sem(base); // pausa, ou o usuário já seguiu: a resposta só entra no registro e nos cartões
      if (s.pendente) {
        const texto = s.pendente;
        return { estado: { ...base, pendente: "", legenda: { quem: "eu", texto }, resumo: { ...resumo, turnos: resumo.turnos + 1 } }, efeitos: [{ tipo: "enviar", texto }] };
      }
      if (!s.falar || e.frases.length === 0) return sem({ ...base, fase: "ouvindo" });
      const [primeira, ...resto] = e.frases;
      return { estado: { ...base, fase: "falando", falando: primeira!, fila: resto }, efeitos: [{ tipo: "falar", frase: primeira! }] };
    }
    case "frase-fim": {
      if (s.fase !== "falando") return sem(s);
      if (s.fila.length === 0) return sem({ ...s, fase: "ouvindo", falando: "" });
      const [proxima, ...resto] = s.fila;
      return { estado: { ...s, falando: proxima!, fila: resto }, efeitos: [{ tipo: "falar", frase: proxima! }] };
    }
    case "falha": {
      const novo: Estado = { ...s, erro: e.mensagem, pendente: "", legenda: { quem: "ia", texto: e.mensagem } };
      return sem(s.fase === "pensando" ? { ...novo, fase: emPausa(s) ? "pausa" : "ouvindo" } : novo);
    }
    case "mudo": {
      if (e.valor === s.mudo) return sem(s);
      if (e.valor) return { estado: { ...s, mudo: true, autoMudo: !!e.auto, fase: "pausa", parcial: "", fila: [], falando: "" }, efeitos: [{ tipo: "parar-fala" }, { tipo: "parar-escuta" }] };
      const fase: Fase = s.offline ? "pausa" : "ouvindo";
      return { estado: { ...s, mudo: false, autoMudo: false, fase }, efeitos: s.offline ? [] : [{ tipo: "escutar" }] };
    }
    case "rede": {
      const offline = !e.online;
      if (offline === s.offline) return sem(s);
      if (offline) return { estado: { ...s, offline: true, fase: "pausa", parcial: "", fila: [], falando: "" }, efeitos: [{ tipo: "parar-fala" }, { tipo: "parar-escuta" }] };
      return { estado: { ...s, offline: false, fase: s.mudo ? "pausa" : "ouvindo" }, efeitos: s.mudo ? [] : [{ tipo: "escutar" }] };
    }
    case "config":
      return sem({ ...s, bargeIn: e.bargeIn ?? s.bargeIn, falar: e.falar ?? s.falar });
    case "desligar":
      return { estado: { ...s, fase: "encerrada", parcial: "", fila: [], falando: "" }, efeitos: [{ tipo: "parar-fala" }, { tipo: "parar-escuta" }, { tipo: "encerrar" }] };
  }
}

/** O que o orb mostra (data-st do preview). */
export const orbDe = (f: Fase): "listen" | "user" | "think" | "speak" | "pause" =>
  f === "usuario" ? "user" : f === "pensando" ? "think" : f === "falando" ? "speak" : f === "pausa" || f === "encerrada" ? "pause" : "listen";

export const statusDe = (s: Estado): string =>
  s.offline || (s.mudo && s.autoMudo) ? "Em pausa…" : s.mudo ? "Microfone desligado" : { ouvindo: "Ouvindo…", usuario: "Ouvindo você…", pensando: "Pensando…", falando: "Falando…", pausa: "Em pausa…", encerrada: "Encerrada" }[s.fase];

/** Texto que a voz lê: curto. O detalhe (itens, valores, parcelas) fica nos cartões; com cartões e resposta longa, só as duas primeiras frases. */
export function falaDaResposta(mensagem: string, o: { cartoes: number; confirmacao: boolean }): string {
  let t = mensagem.replace(/[*_`#>]/g, "").replace(/\s+/g, " ").trim();
  if (o.cartoes > 0 && t.length > 220) {
    const f = frasesDe(t);
    t = f.slice(0, 2).join(" ") + " Os detalhes estão nos cartões.";
  }
  if (o.confirmacao && !/confirmo/i.test(t)) t += " Diga «confirmo» para gravar, ou toque no botão.";
  return t.trim();
}
