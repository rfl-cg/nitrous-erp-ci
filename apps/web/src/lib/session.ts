// Sessão: access token só em memória; refresh token em cookie HttpOnly (a API cuida dele).
import { cabecalhoIdempotencia } from "./idempotencia";
import { ApiError, createApi, lerProblema, type Schemas } from "@nitrous/api-client";
import { ehStatus } from "./erro";
import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { apagarDadosDoAparelho, metaGlobal, reabrirAparelho } from "./offline/armazem";
import { podeComPermissoes } from "./permissoes";
import { ehErroDeRede } from "./offline/rede";
import { ehSuspensao, marcarSuspensao } from "./offline/envio";
import { aceitarToken, adotarDonoDoAparelho, definirDono, donoDoCampo, donoDoToken, esquecerSessaoDoCampo, outraPessoaEntrou, marcarSessaoRecusada, recusaDaSessao, sessaoRecusada } from "./offline/sessao-recusada";
import { criarEsfriamento, decidirRenovacao, esperaDe, lerTokenRenovado, ServidorIndisponivel, valeTentarDeNovo } from "./renovar-sessao";
import { consumirRetornoOAuth, descartarRetornoDeOutra } from "./retorno-oauth";
import { limparVoltar } from "./voltar-central";
import { CHAVE_DICA, ehModoVendedor } from "./tamanho-tela";
import { apagarEscolhidos } from "./recentes";
import { apagar, consumir, gravar, gravarJson, lerJson } from "./armazenamento";
import { encerrarSuporteNaAba, lerSuporte, TELA_SUPORTE } from "./suporte";
import { noPrazo } from "./agora";
import { pedirConfirmacao } from "./confirmacao-reforcada";
import { criarAvisos } from "./store-externo";
import { qc } from "./query-client";
import { acompanharLoja, adotarDepoisDaTroca, esquecerLojaDaTela, gravou, lojaDaTela, perguntarLojaMudou, temSemSalvar } from "./loja-da-tela";
import { comTrava } from "./trava";

const marcaSuporte = lerSuporte();
let accessToken: string | null = marcaSuporte?.token || null;
// CD-17: aba de acesso de suporte, aberta ou já terminada: nunca renova pelo cookie (que é de outra conta, a de quem atende).
const emSuporte = marcaSuporte !== null;
// O JWT pendente dura uma hora e só acessa as rotas de confirmação. Sem refresh token nessa
// etapa, o sessionStorage mantém a confirmação de cadastro ao recarregar a aba.
const CHAVE_CONFIRMACAO = "nitrous.confirmacao-email";
type EntradaPendente = { token: string; ate: number; cadastro: boolean; estado: Schemas["ConfirmacaoEmail"] };
const ehEntrada = (v: unknown): v is EntradaPendente =>
  typeof v === "object" && v !== null && typeof (v as EntradaPendente).token === "string" && typeof (v as EntradaPendente).ate === "number";
// Sem armazenamento, a confirmação continua funcionando em memória.
let entradaPendente: EntradaPendente | null = lerJson("sessao", CHAVE_CONFIRMACAO, null, ehEntrada);
if (entradaPendente && entradaPendente.ate <= Date.now()) entradaPendente = null;

function guardarConfirmacao(entrada: EntradaPendente | null) {
  entradaPendente = entrada;
  if (entrada) gravarJson("sessao", CHAVE_CONFIRMACAO, entrada);
  else apagar("sessao", CHAVE_CONFIRMACAO);
}
const avisosSessao = criarAvisos();
const notify = avisosSessao.avisar;

export const onSessionChange = avisosSessao.assinar;

const estaNoCampo = () => ehModoVendedor(window.location.pathname);

/**
 * A sessão acabou por decisão do servidor: apaga do aparelho o que dá para baixar de novo (catálogo, clientes, leituras, miniaturas) e o
 * «quem sou eu». Pedido ainda não enviado FICA (nunca se perde trabalho do vendedor em silêncio), no escopo do dono, e sobe quando ele entrar.
 */
const encerrarAparelho = () => apagarDadosDoAparelho({ manterNaoEnviados: true }).catch(() => {}); // melhor-esforço: a sessão já acabou; o que sobrar no aparelho é cache que se baixa de novo (o pedido não enviado fica de propósito)

// Uma renovação por vez: cargas e 401s simultâneos (efeitos duplicados, várias consultas) compartilham a mesma chamada.
let emVoo: Promise<string | null> | null = null;
let emVooLoja: string | undefined;

/** CD-17: avisa o servidor do fim do acesso de suporte. Melhor-esforço: sem rede ele vence sozinho no prazo. */
const encerrarSuporteNoServidor = () =>
  fetch("/v1/auth/suporte/encerrar", { method: "POST", keepalive: true, headers: { Authorization: `Bearer ${accessToken}` } }).catch(() => {}); // melhor-esforço: o prazo encerra de qualquer jeito

/** CD-17: o acesso acabou. Nada da empresa fica na aba: token, armazenamento, consultas em memória e a própria tela. */
function sairDoSuporteNaTela() {
  accessToken = null;
  encerrarSuporteNaAba();
  qc.clear();
  document.body.hidden = true; // enquanto a navegação não chega (ou sem rede)
  window.location.replace(TELA_SUPORTE);
}

// CD-17 (SUP-01): passado o prazo, a aba encerra o acesso sozinha, em qualquer tela e sem depender de resposta do servidor.
if (marcaSuporte) {
  if (marcaSuporte.token) {
    // +1 s: o servidor conta o que resta em segundos inteiros; assim o encerramento chega já vencido e fica registrado como «prazo»
    const conferir = noPrazo(marcaSuporte.fim + 1000, () => {
      if (accessToken === null) return;
      void encerrarSuporteNoServidor();
      sairDoSuporteNaTela();
    });
    document.addEventListener("visibilitychange", conferir); // aparelho que dormiu atrasa o temporizador
  }
  // «voltar» do navegador pode trazer a tela antiga inteira da memória (bfcache)
  window.addEventListener("pageshow", (e) => {
    if (e.persisted && !lerSuporte()?.token) sairDoSuporteNaTela();
  });
}

function refresh(lojaId?: string): Promise<string | null> {
  if (emSuporte) {
    if (lojaId) return Promise.reject(new Error("Acesso de suporte: somente leitura. Não é possível trocar de loja."));
    if (accessToken !== null) sairDoSuporteNaTela(); // recusado pelo servidor: o acesso acabou
    else encerrarSuporteNaAba();
    return Promise.resolve(null);
  }
  if (emVoo && emVooLoja === lojaId) return emVoo;
  const anterior = emVoo;
  emVooLoja = lojaId;
  // trocar de loja espera a renovação em voo terminar: duas renovações com o mesmo cookie ao mesmo tempo geram sessões soltas
  // melhor-esforço: o erro da renovação anterior chega a quem a esperou; aqui só importa que ela terminou
  const p: Promise<string | null> = (anterior ? anterior.catch(() => null) : Promise.resolve(null)).then(() => renovarComEspera(lojaId)).finally(() => {
    if (emVoo === p) emVoo = null;
  });
  emVoo = p;
  return p;
}

/** ROB-06: servidor indisponível não encerra a sessão; espera (`Retry-After`) fora da trava entre abas e tenta uma vez mais. */
const esfriamento = criarEsfriamento();
// campo-54: a espera de uma renovação que falhou sem rede não vale depois que o navegador diz que a rede voltou: o primeiro 401 já
// renova, em vez de repetir por até 5 s o erro de quando não havia sinal
if (typeof window !== "undefined") window.addEventListener("online", () => esfriamento.limpar());
async function renovarComEspera(lojaId?: string): Promise<string | null> {
  const recente = esfriamento.ativo();
  if (recente) throw recente; // acabou de falhar: não martela o servidor
  try {
    try {
      // Entre abas: as renovações do mesmo navegador sobem uma por vez (o cookie já vem renovado pela aba anterior), em vez de
      // várias abas reapresentarem o mesmo token e estourarem o teto de reusos do servidor.
      const t = await comTrava("nitrous-refresh", () => renovar(lojaId));
      esfriamento.limpar();
      return t;
    } catch (e) {
      if (!(e instanceof ServidorIndisponivel) || !valeTentarDeNovo(e, navigator.onLine)) throw e;
      await new Promise((r) => setTimeout(r, e.esperaS * 1000));
      const t = await comTrava("nitrous-refresh", () => renovar(lojaId));
      esfriamento.limpar();
      return t;
    }
  } catch (e) {
    if (e instanceof ServidorIndisponivel) esfriamento.registrar(e);
    else esfriamento.limpar();
    throw e;
  }
}

/** Chamadas de /auth/* não renovam a sessão sozinhas: renova e tenta uma vez mais quando o access token venceu. */
export async function comRenovacao<T>(fn: () => Promise<T>): Promise<T> {
  try {
    return await fn();
  } catch (e) {
    if (!ehStatus(e, 401) || !(await refresh())) throw e;
    return fn();
  }
}

// Prazo de uma requisição: na renovação, uma pendurada seguraria o Web Lock e travaria a renovação das outras abas.
export function sinalDeTempo(ms: number): AbortSignal | undefined {
  if (typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function") return AbortSignal.timeout(ms);
  if (typeof AbortController === "undefined") return undefined;
  const c = new AbortController();
  setTimeout(() => c.abort(), ms);
  return c.signal;
}

async function renovar(lojaId?: string): Promise<string | null> {
  // sessão recusada: nada renova até a pessoa entrar de novo nesta aba (senão o cookie de outra aba, talvez de outra pessoa, voltaria a valer)
  if (sessaoRecusada()) return null;
  let res: Response;
  try {
    res = await fetch("/v1/auth/refresh", {
      signal: sinalDeTempo(10_000),
      method: "POST",
      // o servidor troca o token ao responder: recarregar ou sair da página no meio não pode cancelar o pedido, senão o cookie novo se perde
      // e o antigo, reapresentado depois da janela de graça, derruba todas as sessões da família (SESSAO-CAMPO)
      keepalive: true,
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(lojaId ? { loja_id: lojaId } : {}),
    });
  } catch {
    throw new ServidorIndisponivel(esperaDe(null), true); // rede caída ou prazo esgotado: a sessão não é tocada
  }
  const decisao = decidirRenovacao(res.status);
  if (decisao === "indisponivel") throw new ServidorIndisponivel(esperaDe(res.headers.get("Retry-After")), false);
  if (decisao === "encerrar") {
    if (res.status === 403) {
      const erro = await lerProblema(res);
      // SEG-77: endereço bloqueado não é fim de sessão: nada é apagado do aparelho e a renovação volta quando o bloqueio sair
      if (ehSuspensao(await ApiError.daResposta(res, erro))) {
        throw new ServidorIndisponivel(esperaDe(null), false);
      }
      // no campo, pedir uma loja cujo acesso foi tirado não acaba com a sessão: só a troca não acontece
      if (lojaId && estaNoCampo() && erro.detail?.includes("acesso a esta loja")) throw await ApiError.daResposta(res, erro);
      if (erro.detail?.includes("seu IP")) ipNegado(erro.detail);
    }
    // só avisa quando havia sessão (evita laço: sem cookie → sem sessão → revalida rotas → tenta de novo)
    const tinhaSessao = accessToken !== null;
    accessToken = null;
    if (recusaDaSessao(res.status, estaNoCampo())) marcarSessaoRecusada(true); // antes de o 401 voltar a quem pediu: a fila já não grava recusa
    if (res.status === 401 || res.status === 403) marcarEquipe(false);
    // o servidor encerrou a sessão (401/403, não uma falha de rede nem um 5xx): os dados do campo não ficam legíveis no aparelho
    if ((res.status === 401 || res.status === 403) && (tinhaSessao || estaNoCampo())) void encerrarAparelho();
    if (tinhaSessao) notify();
    return null;
  }
  const novo = await lerTokenRenovado(res); // ROB-88: 2xx sem JSON ou sem token lança ServidorIndisponivel e deixa o token anterior
  // conferência única antes de qualquer envio ou gravação do campo: a sessão que chegou é a do dono destes dados
  if (!aceitarToken(novo, estaNoCampo())) return (accessToken = null);
  accessToken = novo;
  marcarSuspensao(false); // a renovação não grava: responder quer dizer que o endereço não está bloqueado
  marcarEquipe(true);
  return accessToken;
}

/** CRM-G12: este navegador é de quem trabalha no ERP; a página do link do orçamento não conta a abertura dele. */
export const MARCA_EQUIPE = "nitrous-equipe";
function marcarEquipe(sim: boolean) {
  // sem armazenamento (ler/gravar/apagar devolvem falso): a abertura do vendedor pode contar
  if (sim) gravar("local", MARCA_EQUIPE, "1");
  else apagar("local", MARCA_EQUIPE);
}

const AVISO = "nitrous.aviso-login";

/** O IP saiu da lista permitida no meio da sessão: encerra a sessão local e deixa o aviso para a tela de login. */
function ipNegado(mensagem: string) {
  if (accessToken === null) return;
  gravar("sessao", AVISO, mensagem); // sem armazenamento: o login só não mostra o aviso
  accessToken = null;
  void encerrarAparelho();
  notify();
}

/** Lê e apaga o aviso deixado por uma sessão encerrada. */
export function consumirAvisoLogin() {
  return consumir("sessao", AVISO) ?? "";
}

/** O último «quem sou eu» que o Modo vendedor viu: com ele o campo abre sem sinal (LX-00a). Só o /campo grava (`gravarSessaoCampo`); o ERP não guarda nada no aparelho. */
export const ultimoMe = metaGlobal<Schemas["Me"]>("ultimo-me");
/** Quando o servidor confirmou essa pessoa pela última vez (relógio do aparelho), e de quem é: sem isso o campo não abre sem sinal. */
export const sessaoCampo = metaGlobal<{ user_id: string; validado_em: string }>("sessao-campo");
/** Sem sinal o app abre com os dados locais por até 14 dias desde a última vez que o servidor confirmou a pessoa; depois, só entrando de novo online. */
export const VALIDADE_OFFLINE_MS = 14 * 24 * 3600 * 1000;

/** O «quem sou eu» do aparelho, se ainda vale para abrir sem sinal: confirmado online, da mesma pessoa e dentro do prazo. */
export async function meDoAparelho(agora = Date.now()): Promise<Schemas["Me"] | undefined> {
  const [me, s] = await Promise.all([ultimoMe.ler(), sessaoCampo.ler()]);
  if (!me || !s || s.user_id !== me.user_id) return undefined;
  const em = Date.parse(s.validado_em);
  return Number.isFinite(em) && agora - em <= VALIDADE_OFFLINE_MS ? me : undefined;
}

/**
 * O servidor confirmou quem entrou (só no /campo). Se é outra pessoa que a do aparelho, o catálogo, os clientes e o «quem sou eu» da
 * anterior saem do aparelho (o que ela ainda não enviou fica, no escopo dela, e sobe na sessão dela); depois grava esta pessoa.
 */
export async function gravarSessaoCampo(me: Schemas["Me"], confirmadoEm = Date.now()): Promise<void> {
  await apagarSeOutraPessoa(me.user_id);
  await ultimoMe.gravar(me);
  await sessaoCampo.gravar({ user_id: me.user_id, validado_em: new Date(confirmadoEm).toISOString() });
}

/**
 * Quem entrou neste aparelho não é a pessoa que o campo guardou (ou não dá para saber): o catálogo, os clientes, o «quem sou eu» e o
 * registro da sessão da anterior saem. O que ela não enviou fica, no escopo dela. Sem registro anterior não há o que proteger.
 */
export async function apagarSeOutraPessoa(userId?: string): Promise<void> {
  const antiga = await sessaoCampo.ler();
  if (userId && (!antiga || antiga.user_id === userId)) return;
  await apagarDadosDoAparelho({ manterNaoEnviados: true });
}

/**
 * Login ou cadastro, em qualquer tela (não só no /campo): antes de o app seguir, o aparelho confere quem entrou pelo servidor e tira
 * os dados de outra pessoa. Se não der para saber quem entrou, apaga por segurança (LX-00a: o campo não abre dados alheios sem sinal).
 */
async function trocarPessoaDoAparelho() {
  reabrirAparelho();
  let userId: string | undefined;
  try {
    userId = (await api.call(api.client.GET("/auth/me"))).user_id;
  } catch {
    // melhor-esforço: sem o «quem sou eu»: apagarSeOutraPessoa apaga por segurança
  }
  await apagarSeOutraPessoa(userId);
}

export const api = createApi({ getToken: () => accessToken ?? entradaPendente?.token ?? null, refresh: () => refresh(), getDono: () => (accessToken && estaNoCampo() ? donoDoCampo() ?? null : null), onIPNegado: ipNegado, onSomenteLeitura: () => void qc.invalidateQueries({ queryKey: ["conta-plano"] }), onConfirmacao: pedirConfirmacao,
  // TROCA-LOJA-63: a loja em que a tela foi aberta vai em toda gravação
  getLoja: () => (accessToken ? lojaDaTela()?.id ?? null : null), onLojaMudou: perguntarLojaMudou, onGravou: gravou });

export const estadoEmailQuery = {
  queryKey: ["confirmacao-email"],
  queryFn: async () => (await api.call(api.client.GET("/auth/email/estado"))) ?? null,
  retry: false,
};

async function aplicarEntrada(t: Schemas["Tokens"], cadastro: boolean) {
  const estado = t.confirmacao_email;
  if (estado && !estado.troca) {
    accessToken = null;
    guardarConfirmacao({ token: t.access_token, ate: Date.now() + t.expires_in * 1000, estado, cadastro });
  } else {
    await session.aceitarConfirmacao(t);
  }
  return estado;
}

/** O campo desta carga abriu com os dados do aparelho, sem o servidor confirmar. */
let abriuDoAparelho = false;

export const session = {
  get suporte() {
    return emSuporte;
  },
  get token() {
    return accessToken;
  },
  get confirmacao() {
    return entradaPendente;
  },
  atualizarConfirmacao(estado: Schemas["ConfirmacaoEmail"]) {
    if (entradaPendente) guardarConfirmacao({ ...entradaPendente, estado });
  },
  async aceitarConfirmacao(t: Schemas["Tokens"]) {
    guardarConfirmacao(null);
    accessToken = t.access_token;
    esquecerLojaDaTela();
    esquecerSessaoDoCampo();
    definirDono(donoDoToken(t.access_token));
    descartarRetornoDeOutra(donoDoCampo());
    await trocarPessoaDoAparelho();
    notify();
  },
  /** Tenta recuperar a sessão pelo cookie (ao abrir o app). */
  async restore() {
    if (accessToken) return true;
    if (entradaPendente) return false;
    return (await refresh()) !== null;
  },
  /**
   * `restore` para o /campo: sem rede não dá para renovar a sessão, mas quem já entrou neste aparelho abre o app com os dados locais,
   * desde que o servidor a tenha confirmado nos últimos 14 dias (`meDoAparelho`). Sessão recusada pelo servidor não abre.
   */
  async restoreCampo() {
    // SESSAO-CAMPO-2: aberto sem sinal e recusado depois (ou outra pessoa entrou em outra aba), a tela fica (o que se digita não se perde)
    // até a pessoa tocar em «Entrar de novo»
    const fica = () => (abriuDoAparelho || outraPessoaEntrou()) && sessaoRecusada();
    if (fica()) return true;
    try {
      // campo-54: a recusa pode chegar enquanto esta carga de rota esperava a renovação (o sinal acabou de voltar): a tela fica igual,
      // sem pular para o login por cima do pedido
      return (await session.restore()) || fica();
    } catch (e) {
      if (ehErroDeRede(e) || e instanceof ServidorIndisponivel) {
        const me = await meDoAparelho();
        adotarDonoDoAparelho(me?.user_id);
        return (abriuDoAparelho = me !== undefined);
      }
      throw e;
    }
  },
  /** Com a verificação em duas etapas ligada (ou exigida pelo grupo), a senha certa devolve `verificacao` no lugar da sessão (YT-04). */
  async login(email: string, senha: string): Promise<{ confirmacao?: Schemas["ConfirmacaoEmail"]; verificacao?: Schemas["VerificacaoPendente"] }> {
    const t = await api.call(api.client.POST("/auth/login", { body: { email, senha } }));
    if (t.verificacao) return { verificacao: t.verificacao };
    return { confirmacao: await aplicarEntrada(t, false) };
  },
  /** Segunda etapa da entrada: código do aplicativo ou de recuperação (YT-04). */
  async entrarComCodigo(desafio: string, codigo: string, metodo: "app" | "enviado" = "app") {
    const t = await api.call(api.client.POST("/auth/2fa/verificar", { body: { desafio, codigo, metodo } }));
    return { confirmacao: await aplicarEntrada(t, false), recuperacaoRestantes: t.recuperacao_restantes };
  },
  /** Grupo que exige: liga a verificação na entrada. A sessão só vale depois de `aceitarEntrada`, quando a pessoa guardou os códigos. */
  async ligarNaEntrada(desafio: string, codigo: string) {
    return api.call(api.client.POST("/auth/2fa/configurar/confirmar", { body: { desafio, codigo } }));
  },
  aceitarEntrada(t: Schemas["Tokens"]) {
    return aplicarEntrada(t, false);
  },
  /** `chave` (SAAS-04): o reenvio com a mesma chave devolve a conta já criada. `aoResponder` recebe o plano registrado. */
  async cadastrar(body: Schemas["CadastroInput"], chave?: string, aoResponder?: (t: Schemas["Tokens"]) => void) {
    const t = await api.call(api.client.POST("/auth/cadastro", { body, params: chave ? { header: cabecalhoIdempotencia(chave) } : undefined }));
    aoResponder?.(t);
    return aplicarEntrada(t, true);
  },
  /** Renova a sessão agora: depois que o aparelho vira confiável (PERM-20), o token novo já vem sem a restrição. */
  async renovar() {
    await refresh();
    notify();
  },
  /** `false`: o servidor não trocou (sessão recusada ou encerrada). */
  async trocarLoja(lojaId: string) {
    const token = await refresh(lojaId);
    // TROCA-LOJA-63: a troca foi a pedido da pessoa: a tela passa a ser da loja nova
    if (token !== null && !sessaoRecusada()) adotarDepoisDaTroca(lojaId, qc.getQueryData<Schemas["Me"]>(["me"]), token);
    if (!sessaoRecusada()) notify(); // recusada: a tela fica com o aviso (quem chamou diz que a loja não mudou)
    return token !== null;
  },
  /**
   * Grupo econômico (EMP-02): abre a sessão da mesma pessoa em outra empresa, sem novo login. O servidor devolve o par de tokens
   * da empresa de destino (o cookie de refresh troca junto) e revoga o da origem; o aparelho larga os dados da empresa anterior.
   */
  async trocarEmpresa(tenantId: string) {
    const t = await comRenovacao(() => api.call(api.client.POST("/auth/trocar-empresa", { body: { tenant_id: tenantId } })));
    accessToken = t.access_token;
    esquecerLojaDaTela();
    definirDono(donoDoToken(t.access_token));
    await trocarPessoaDoAparelho();
    notify();
  },
  /** Troca a própria senha. O access token pode ter vencido (/auth/* não renova sozinho): renova e tenta uma vez mais. */
  async trocarSenha(senhaAtual: string, senhaNova: string) {
    const enviar = () => api.call(api.client.POST("/auth/minha-senha", { body: { senha_atual: senhaAtual, senha_nova: senhaNova } }));
    try {
      await enviar();
    } catch (e) {
      if (!ehStatus(e, 401) || !(await refresh())) throw e;
      await enviar();
    }
  },
  /**
   * Sai e apaga tudo o que o campo guardou no aparelho (vendas-campo.md §9). Quem chama avisa antes se há pedido não enviado
   * (`avisoDeSaida`): aqui nada mais pergunta. A saída sempre segue; `aparelhoLimpo: false` quando a limpeza do aparelho não completou
   * (ROB-103): quem chama passa o resultado a `avisarSeAparelhoSujo`.
   */
  async logout(): Promise<{ aparelhoLimpo: boolean }> {
    if (emSuporte) {
      // CD-17: sair encerra só o acesso de suporte; a sessão de quem atende (cookie) e os dados do aparelho ficam
      if (accessToken) await encerrarSuporteNoServidor();
      accessToken = null;
      encerrarSuporteNaAba();
      qc.clear();
      notify();
      return { aparelhoLimpo: true };
    }
    await Promise.race([import("./push").then((m) => m.cancelarPushAoSair()), new Promise((ok) => setTimeout(ok, 2500))]).catch(() => undefined); // melhor-esforço: cancelar o push do aparelho nunca trava a saída
    // sessão recusada: o que ainda não subiu fica (pode ser de quem entrou em outra aba), como o aviso da tela diz
    const manterNaoEnviados = sessaoRecusada();
    // recusada não quer dizer morta (IP, horário, empresa suspensa): a saída encerra no servidor, a menos que o cookie já seja de outra pessoa
    if (!outraPessoaEntrou()) await fetch("/v1/auth/logout", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" }).catch(() => {}); // melhor-esforço: sem rede o aviso de saída não chega ao servidor; a saída deste aparelho segue logo abaixo
    esquecerSessaoDoCampo();
    abriuDoAparelho = false;
    consumirRetornoOAuth();
    accessToken = null;
    esquecerLojaDaTela();
    guardarConfirmacao(null);
    limparVoltar();
    apagar("local", CHAVE_DICA); // A-01: o próximo a entrar neste navegador não herda o Tamanho da tela
    apagarEscolhidos(); // sugestoes-63: nem os últimos clientes e produtos escolhidos
    const { completo } = await apagarDadosDoAparelho({ manterNaoEnviados }).catch(() => ({ completo: false })); // falha inesperada: a saída segue e quem chamou avisa
    notify();
    return { aparelhoLimpo: completo };
  },
};

export type Me = Schemas["Me"];

/** Quando o servidor respondeu o «quem sou eu» nesta carga do app (0 = ainda não respondeu: o que a tela tem veio do aparelho). */
let meConfirmadoEm = 0;
export const meConfirmadoPeloServidorEm = () => meConfirmadoEm;

/** A consulta do «quem sou eu»: as telas (useMe) e o roteador (a abertura direta do Modo vendedor) usam a mesma, então a segunda não vai ao servidor. */
export const meQuery = {
  queryKey: ["me"] as const,
  queryFn: async (): Promise<Me> => {
    try {
      const me = await api.call(api.client.GET("/auth/me"));
      meConfirmadoEm = Date.now();
      // só no Modo vendedor: o servidor confirmou quem é; guarda para abrir sem sinal (e troca os dados do aparelho se mudou a pessoa)
      if (estaNoCampo()) await gravarSessaoCampo(me, meConfirmadoEm).catch(() => {}); // melhor-esforço: só guarda o «quem sou eu» para abrir sem sinal; a próxima confirmação do servidor grava de novo
      return me;
    } catch (e) {
      // só no Modo vendedor: sem sinal, abre com o último «quem sou eu» confirmado (e dentro do prazo) guardado no aparelho
      // SEG-77: endereço bloqueado vale como sem sinal: o campo segue com o que o aparelho tem
      const guardado = (ehErroDeRede(e) || e instanceof ServidorIndisponivel || ehSuspensao(e)) && estaNoCampo() ? await meDoAparelho() : undefined;
      if (guardado && adotarDonoDoAparelho(guardado.user_id)) return guardado;
      throw e;
    }
  },
  staleTime: 5 * 60_000,
  networkMode: "offlineFirst" as const,
};

export function useMe() {
  return useQuery(meQuery);
}

/**
 * TROCA-LOJA-63: a loja de um formulário de documento (venda, nota, relatório): a da tela, a mesma que vai em `X-Nitrous-Loja`.
 * Só lê. Nada digitado não basta para mudar de loja: um formulário aberto continua onde nasceu (lib/loja-da-tela.ts decide).
 */
export function useLojaDaTela(): string {
  const doTopo = useMe().data?.loja_atual.id; // assina o «quem sou eu»: a tela redesenha quando ele muda
  return lojaDaTela()?.id ?? doTopo ?? "";
}

/**
 * TROCA-LOJA-63: a loja de uma tela que mostra o que é da loja do topo (dados, configurações fiscais e da NFS-e). Com algo não salvo
 * nela, continua na loja em que a pessoa começou, para isso não ser apagado nem gravado em outra. `escolhida` é a do seletor da própria
 * tela, se houver; `aoSeguir` roda quando a tela passa a mostrar outra loja do topo (copiar de novo).
 */
export function useLojaDoFormulario(escolhida?: string, aoSeguir?: () => void): string {
  const doTopo = useMe().data?.loja_atual.id;
  const [loja, setLoja] = useState(doTopo ?? "");
  // depois de desenhar (nada de efeito durante o desenho); roda a cada vez: o «algo não salvo» não avisa quando deixa de haver
  // eslint-disable-next-line react-hooks/exhaustive-deps -- sem dependências de propósito: não há laço, o setLoja iguala as duas lojas
  useEffect(() => {
    if (doTopo && doTopo !== loja && !temSemSalvar()) {
      setLoja(doTopo);
      aoSeguir?.();
    }
  });
  // a tela que passou a mostrar a loja do topo passa também a gravar nela
  useEffect(() => { if (loja && loja === doTopo) acompanharLoja(loja); }, [loja, doTopo]);
  return escolhida || loja || doTopo || "";
}

/** Verifica permissão no formato "cadastros.clientes.criar" (aceita "*" e "cadastros.*"; "a|b" = qualquer uma delas). */
export function can(me: Me | undefined, perm: string) {
  if (!me) return false;
  return podeComPermissoes(me.permissoes, perm, me.permissoes_negadas);
}

/** Quem gere o grupo econômico (EMP-02): só o administrador da empresa (permissão «*»). Um só lugar para o menu da conta (computador) e a gaveta (toque). */
export const gereGrupoEconomico = (me: { permissoes?: string[] | null } | undefined) => !!me?.permissoes?.includes("*");

/**
 * PERM-18b: «<recurso>.imprimir» nasce igual ao «ver», sem concessão própria. Só some a impressão que as camadas novas negaram
 * (o servidor recusa do mesmo jeito); por isso não passa por `can`, que exigiria a chave concedida.
 */
export function usePodeImprimir() {
  const { data } = useMe();
  return (recurso: string) => !data?.permissoes_negadas?.includes(`${recurso}.imprimir`);
}

export function useCan() {
  const { data } = useMe();
  return (perm: string) => can(data, perm);
}

export function useInvalidateAll() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries();
}
