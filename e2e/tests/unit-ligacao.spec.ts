import { expect, test } from "@playwright/test";
import { BARGE_SUSTENTADO_MS, criarLigacao, JANELA_ECO_MS, MAX_TURNOS_IA, type Turno } from "../../apps/web/src/assistente-ia/conversa/ligacao/controle";
import { ehConfirmacaoFalada, ehEco, estadoInicial, falaDaResposta, frasesDe, orbDe, passo, statusDe, type Estado, type Evento } from "../../apps/web/src/assistente-ia/conversa/ligacao/maquina";
import { escutaServidor, type CallbacksEscuta, type Provedor } from "../../apps/web/src/assistente-ia/conversa/ligacao/provedor";

// CO-05: a máquina de estados do modo ligação, sem navegador nem microfone (módulos puros). Roda no desktop, sem página.
const roda = (s: Estado, ...es: Evento[]) => es.reduce((a, e) => passo(a.estado, e), { estado: s, efeitos: [] as ReturnType<typeof passo>["efeitos"] });

test("detecção de fala: ouvindo → usuário → pensando, e o texto final sai para o assistente", () => {
  let r = roda(estadoInicial(), { t: "fala-inicio" });
  expect(r.estado.fase).toBe("usuario");
  r = roda(r.estado, { t: "parcial", texto: "cliente ma" });
  expect(r.estado.legenda).toEqual({ quem: "eu", texto: "cliente ma" });
  r = roda(r.estado, { t: "final", texto: "cliente maria" });
  expect(r.estado.fase).toBe("pensando");
  expect(r.efeitos).toEqual([{ tipo: "enviar", texto: "cliente maria" }]);
  expect(r.estado.resumo.turnos).toBe(1);
  expect(orbDe(r.estado.fase)).toBe("think");
});

test("resposta é falada frase a frase e volta a ouvir no fim", () => {
  let r = roda(estadoInicial(), { t: "final", texto: "oi" });
  r = roda(r.estado, { t: "resposta", frases: ["Primeira.", "Segunda."], cartoes: 0, confirmacao: false });
  expect(r.estado.fase).toBe("falando");
  expect(r.efeitos).toEqual([{ tipo: "falar", frase: "Primeira." }]);
  r = roda(r.estado, { t: "frase-fim" });
  expect(r.efeitos).toEqual([{ tipo: "falar", frase: "Segunda." }]);
  r = roda(r.estado, { t: "frase-fim" });
  expect(r.estado.fase).toBe("ouvindo");
});

test("falar por cima (barge-in) corta a voz, esvazia a fila e marca a interrupção; sem a opção, ignora", () => {
  const falando = (barge: boolean) => {
    let r = roda(estadoInicial({ bargeIn: barge }), { t: "final", texto: "oi" });
    r = roda(r.estado, { t: "resposta", frases: ["A.", "B.", "C."], cartoes: 0, confirmacao: false });
    return r.estado;
  };
  let r = roda(falando(true), { t: "fala-inicio" });
  expect(r.estado.fase).toBe("usuario");
  expect(r.efeitos).toEqual([{ tipo: "parar-fala" }]);
  expect(r.estado.fila).toEqual([]);
  expect(r.estado.interrompeu).toBe(true);
  expect(r.estado.resumo.interrupcoes).toBe(1);
  expect(r.estado.legenda).toMatchObject({ quem: "ia", cortada: true });
  // a frase que terminava depois do corte não faz nada
  r = roda(r.estado, { t: "frase-fim" });
  expect(r.estado.fase).toBe("usuario");
  r = roda(r.estado, { t: "final", texto: "não, outro" });
  expect(r.efeitos).toEqual([{ tipo: "enviar", texto: "não, outro" }]);

  const sem = roda(falando(false), { t: "fala-inicio" }, { t: "parcial", texto: "eco" }, { t: "final", texto: "eco" });
  expect(sem.estado.fase).toBe("falando");
  expect(sem.efeitos).toEqual([]);
});

test("«confirmo» só segue como texto: quem grava é o servidor; o cartão de confirmação fica à espera", () => {
  let r = roda(estadoInicial(), { t: "final", texto: "fecha o pedido" });
  r = roda(r.estado, { t: "resposta", frases: ["Confira o resumo."], cartoes: 2, confirmacao: true });
  expect(r.estado.aguardaConfirmacao).toBe(true);
  r = roda(r.estado, { t: "frase-fim" }, { t: "final", texto: "confirmo" });
  expect(r.efeitos).toEqual([{ tipo: "enviar", texto: "confirmo" }]);
  expect(ehConfirmacaoFalada("Confirmo!")).toBe(true);
  expect(ehConfirmacaoFalada("não confirmo")).toBe(false);
  // gravou: o feito entra no resumo e a espera acaba
  r = roda(r.estado, { t: "resposta", frases: ["Orçamento gerado."], cartoes: 1, confirmacao: false, feito: { texto: "Orçamento 12", link: "/orcamentos/x" } });
  expect(r.estado.aguardaConfirmacao).toBe(false);
  expect(r.estado.resumo.feitos).toEqual([{ texto: "Orçamento 12", link: "/orcamentos/x" }]);
});

test("falar enquanto o assistente pensa não perde a frase: segue assim que a resposta chega", () => {
  let r = roda(estadoInicial(), { t: "final", texto: "cliente maria" }, { t: "final", texto: "e duas caixas" });
  expect(r.estado.pendente).toBe("e duas caixas");
  r = roda(r.estado, { t: "resposta", frases: ["Cliente Maria."], cartoes: 1, confirmacao: false });
  expect(r.estado.fase).toBe("pensando");
  expect(r.efeitos).toEqual([{ tipo: "enviar", texto: "e duas caixas" }]);
});

test("mudo e sem internet pausam a escuta e a voz; voltar retoma", () => {
  let r = roda(estadoInicial(), { t: "final", texto: "oi" }, { t: "resposta", frases: ["Olá."], cartoes: 0, confirmacao: false });
  r = roda(r.estado, { t: "mudo", valor: true });
  expect(r.estado.fase).toBe("pausa");
  expect(r.efeitos).toEqual([{ tipo: "parar-fala" }, { tipo: "parar-escuta" }]);
  expect(roda(r.estado, { t: "final", texto: "oi" }).efeitos).toEqual([]);
  r = roda(r.estado, { t: "rede", online: false }, { t: "mudo", valor: false });
  expect(r.estado.fase).toBe("pausa"); // ainda sem internet
  r = roda(r.estado, { t: "rede", online: true });
  expect(r.estado.fase).toBe("ouvindo");
  expect(r.efeitos).toEqual([{ tipo: "escutar" }]);
  expect(estadoInicial({ online: false }).fase).toBe("pausa");
});

test("desligar encerra de vez e ignora o resto", () => {
  let r = roda(estadoInicial(), { t: "desligar" });
  expect(r.estado.fase).toBe("encerrada");
  expect(r.efeitos).toEqual([{ tipo: "parar-fala" }, { tipo: "parar-escuta" }, { tipo: "encerrar" }]);
  r = roda(r.estado, { t: "final", texto: "oi" });
  expect(r.efeitos).toEqual([]);
});

test("sem voz no aparelho a ligação segue só com legendas; falha volta a ouvir", () => {
  let r = roda(estadoInicial({ falar: false }), { t: "final", texto: "oi" }, { t: "resposta", frases: ["Olá."], cartoes: 0, confirmacao: false });
  expect(r.estado.fase).toBe("ouvindo");
  expect(r.estado.legenda).toEqual({ quem: "ia", texto: "Olá." });
  r = roda(estadoInicial(), { t: "final", texto: "oi" }, { t: "falha", mensagem: "Teto de IA atingido" });
  expect(r.estado.fase).toBe("ouvindo");
  expect(r.estado.erro).toBe("Teto de IA atingido");
});

test("frases curtas, resposta enxuta com cartões e filtro de eco", () => {
  expect(frasesDe("Ok. Maria Souza é o cliente. Quer adicionar itens?")).toEqual(["Ok. Maria Souza é o cliente.", "Quer adicionar itens?"]);
  const longa = "um dois três quatro cinco seis sete oito nove dez ".repeat(8).trim();
  expect(frasesDe(longa).every((f) => f.length <= 160)).toBe(true);
  expect(falaDaResposta("Pronto.", { cartoes: 0, confirmacao: true })).toContain("confirmo");
  const detalhe = "Adicionei três itens ao pedido. ".repeat(10);
  expect(falaDaResposta(detalhe, { cartoes: 1, confirmacao: false })).toContain("Os detalhes estão nos cartões.");
  expect(ehEco("duas caixas de", "Adicionei duas caixas de parafuso ao pedido")).toBe(true);
  expect(ehEco("não espera", "Adicionei duas caixas de parafuso ao pedido")).toBe(false);
});

test("controlador: fala → serviço → voz; falar por cima corta a voz; áudio nunca é guardado (só texto circula)", async () => {
  const falas: string[] = [];
  let fim: (() => void) | null = null;
  let cbs: CallbacksEscuta | null = null;
  const provedor: Provedor = {
    escuta: { tipo: "navegador", iniciar: async (c) => { cbs = c; }, parar: () => { cbs = null; } },
    fala: { suportado: true, falar: (f, aoFim) => { falas.push(f); fim = aoFim; }, parar: () => { const f = fim; fim = null; f?.(); } },
  };
  const enviados: string[] = [];
  const turno: Turno = { fala: "Cliente Maria. Quer mais alguma coisa?", cartoes: [] };
  let ultimo: Estado = estadoInicial();
  const l = criarLigacao({
    provedor, estado: {}, aoMudar: (e) => { ultimo = e; }, aoTurno: () => undefined, aoNivel: () => undefined,
    processar: async (t) => { enviados.push(t); return turno; },
  });
  l.iniciar();
  cbs!.aoFala();
  cbs!.aoFinal("cliente maria");
  await expect.poll(() => falas.length).toBe(1);
  expect(enviados).toEqual(["cliente maria"]);
  expect(ultimo.fase).toBe("falando");
  // a própria voz voltando pelo microfone não interrompe
  cbs!.aoParcial("cliente maria");
  expect(ultimo.fase).toBe("falando");
  // a pessoa fala por cima de verdade
  cbs!.aoParcial("não espera");
  expect(ultimo.fase).toBe("usuario");
  expect(ultimo.resumo.interrupcoes).toBe(1);
  l.encerrar();
  expect(ultimo.fase).toBe("encerrada");
});

// ---- revisão do CO-05: eco tardio, vazamento do microfone, barge-in no modo servidor e freio de custo ----

type Montagem = { cbs: () => CallbacksEscuta; enviados: string[]; falas: string[]; fimDaFala: () => void; l: ReturnType<typeof criarLigacao>; est: () => Estado; relogio: { t: number }; tipo: "navegador" | "servidor" };
function monta(opts: { tipo?: "navegador" | "servidor"; processar?: (t: string) => Promise<Turno>; fala?: string } = {}): Montagem {
  const tipo = opts.tipo ?? "navegador";
  const relogio = { t: 1000 };
  const falas: string[] = [];
  let fim: (() => void) | null = null;
  let cbs: CallbacksEscuta | null = null;
  const provedor: Provedor = {
    escuta: { tipo, iniciar: async (c) => { cbs = c; }, parar: () => undefined },
    fala: { suportado: true, falar: (f, aoFim) => { falas.push(f); fim = aoFim; }, parar: () => { const f = fim; fim = null; f?.(); } },
  };
  const enviados: string[] = [];
  let ultimo: Estado = estadoInicial();
  const l = criarLigacao({
    provedor, estado: {}, aoMudar: (e) => { ultimo = e; }, aoTurno: () => undefined, aoNivel: () => undefined, agora: () => relogio.t,
    processar: opts.processar ?? (async (t) => { enviados.push(t); return { fala: opts.fala ?? "Diga confirmo para gravar o pedido.", cartoes: [] }; }),
  });
  l.iniciar();
  return { cbs: () => cbs!, enviados, falas, fimDaFala: () => { const f = fim; fim = null; f?.(); }, l, est: () => ultimo, relogio, tipo };
}

test("eco tardio: um final com a própria voz (ou um «confirmo» solto) logo depois da fala é ignorado; passada a janela, vale", async () => {
  const m = monta();
  m.cbs().aoFinal("fecha o pedido");
  await expect.poll(() => m.falas.length).toBe(1);
  m.fimDaFala(); // a voz acabou
  expect(m.est().fase).toBe("ouvindo");
  m.relogio.t += 200;
  m.cbs().aoFala();
  m.cbs().aoFinal("confirmo");
  m.cbs().aoFinal("diga confirmo para gravar");
  expect(m.enviados).toEqual(["fecha o pedido"]);
  expect(m.est().fase).toBe("ouvindo"); // o eco descartado não deixa a fase presa em «ouvindo você»
  m.relogio.t += JANELA_ECO_MS + 100;
  m.cbs().aoFinal("confirmo");
  await expect.poll(() => m.enviados.length).toBe(2);
  expect(m.enviados[1]).toBe("confirmo");
});

test("microfone do servidor: parar() durante o pedido de permissão não deixa o microfone aberto", async () => {
  const g = globalThis as Record<string, unknown>;
  const guardado = { nav: Object.getOwnPropertyDescriptor(g, "navigator"), rec: g.MediaRecorder, ctx: g.AudioContext };
  let parou = 0;
  let liberar: (s: unknown) => void = () => undefined;
  const fluxo = { getTracks: () => [{ stop: () => { parou++; } }] };
  Object.defineProperty(g, "navigator", { configurable: true, value: { mediaDevices: { getUserMedia: () => new Promise((r) => { liberar = r; }) } } });
  g.MediaRecorder = class {};
  g.AudioContext = class {};
  try {
    const e = escutaServidor({ transcrever: async () => "" } as never)!;
    const cb: CallbacksEscuta = { aoFala: () => undefined, aoParcial: () => undefined, aoFinal: () => undefined, aoErro: () => undefined };
    const p = e.iniciar(cb);
    e.parar(); // o usuário silenciou ou desligou enquanto o navegador pedia o microfone
    liberar(fluxo);
    await p;
    expect(parou).toBe(1);
  } finally {
    if (guardado.nav) Object.defineProperty(g, "navigator", guardado.nav); else delete g.navigator;
    g.MediaRecorder = guardado.rec;
    g.AudioContext = guardado.ctx;
  }
});

test("servidor: falar por cima exige nível sustentado (~300 ms) e o eco nos finais é filtrado", async () => {
  const m = monta({ tipo: "servidor" });
  m.cbs().aoFinal("fecha o pedido");
  await expect.poll(() => m.falas.length).toBe(1);
  expect(m.est().fase).toBe("falando");
  m.cbs().aoFala(); // um estalo / o início do eco: não interrompe
  expect(m.est().fase).toBe("falando");
  m.cbs().aoNivel?.(0.9);
  m.relogio.t += 100;
  m.cbs().aoNivel?.(0.9);
  expect(m.est().fase).toBe("falando");
  m.relogio.t += 100;
  m.cbs().aoNivel?.(0.1); // caiu: zera a contagem
  m.cbs().aoNivel?.(0.9);
  m.relogio.t += BARGE_SUSTENTADO_MS - 50;
  m.cbs().aoNivel?.(0.9);
  expect(m.est().fase).toBe("falando");
  m.relogio.t += 60;
  m.cbs().aoNivel?.(0.9);
  expect(m.est().fase).toBe("usuario");
  expect(m.est().resumo.interrupcoes).toBe(1);
  // final do servidor com a própria voz, durante a fala e logo depois, não vira turno
  const n = monta({ tipo: "servidor" });
  n.cbs().aoFinal("fecha o pedido");
  await expect.poll(() => n.falas.length).toBe(1);
  n.cbs().aoFinal("diga confirmo para gravar");
  expect(n.enviados).toEqual(["fecha o pedido"]);
  n.fimDaFala();
  n.relogio.t += 300;
  n.cbs().aoFinal("para gravar o pedido");
  expect(n.enviados).toEqual(["fecha o pedido"]);
});

test("freio de custo: ruído curto não vira turno, comando curto vale, teto de 15 respostas de IA e silêncio após 3 falhas", async () => {
  const m = monta();
  m.cbs().aoFinal("é");
  m.cbs().aoFinal("hã");
  m.cbs().aoFinal("maria"); // uma palavra só
  expect(m.enviados).toEqual([]);
  m.cbs().aoFinal("cancela"); // comando conhecido
  await expect.poll(() => m.enviados.length).toBe(1);

  // teto de respostas de IA por ligação
  let ia = 0;
  const t = monta({ processar: async () => { ia++; return { fala: "ok", cartoes: [] }; } });
  for (let i = 0; i < MAX_TURNOS_IA; i++) {
    t.l.digitado(`pedido numero ${i}`);
    await expect.poll(() => ia).toBe(i + 1);
    await expect.poll(() => t.est().fase).not.toBe("pensando");
  }
  t.l.digitado("mais um pedido");
  await expect.poll(() => t.est().mudo).toBe(true);
  expect(ia).toBe(MAX_TURNOS_IA);
  expect(t.est().erro).toContain("15 respostas");

  // 3 falhas seguidas: mudo automático com aviso
  let n = 0;
  const f = monta({ processar: async () => { n++; throw new Error("fora do ar"); } });
  for (let i = 0; i < 3; i++) {
    f.l.digitado(`tenta de novo ${i}`);
    await expect.poll(() => n).toBe(i + 1);
    await expect.poll(() => f.est().fase).not.toBe("pensando");
  }
  await expect.poll(() => f.est().mudo).toBe(true);
  expect(f.est().erro).toContain("Várias falhas");
});

test("aba escondida: o mudo automático aparece como «Em pausa» e o toque em Mudo retoma", () => {
  let r = roda(estadoInicial(), { t: "mudo", valor: true, auto: true });
  expect(r.estado.autoMudo).toBe(true);
  expect(statusDe(r.estado)).toBe("Em pausa…");
  expect(statusDe(roda(estadoInicial(), { t: "mudo", valor: true }).estado)).toBe("Microfone desativado");
  r = roda(r.estado, { t: "mudo", valor: false });
  expect(r.estado.fase).toBe("ouvindo");
  expect(r.estado.autoMudo).toBe(false);
});
