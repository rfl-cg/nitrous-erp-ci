/**
 * DUP-76: o caminho para onde voltar depois do login, quando a pessoa veio de `/oauth/autorizar` ou, no Modo vendedor, teve a sessão
 * encerrada com a tela aberta (SESSAO-CAMPO-2).
 * Gravado no `beforeLoad` da rota e consumido na entrada, no cadastro e na confirmação de e-mail, num lugar só.
 * Ler, gravar e apagar nunca lançam: sem armazenamento (aba privada, política da empresa) o login segue pelo caminho
 * normal (início ou configurar), em vez de parar no meio. Só devolve o que começa com `/oauth/autorizar?` ou é uma tela do `/campo`.
 * Lê e grava por `lib/armazenamento.ts` (DUP-84).
 */
import { consumir, gravar, ler } from "./armazenamento.ts";

const CHAVE = "oauth-retorno";
const CHAVE_DONO = "oauth-retorno-dono";
const PREFIXO = "/oauth/autorizar?";

const ehRetorno = (v: unknown): v is string => typeof v === "string" && (v.startsWith(PREFIXO) || /^\/campo(\/[\w-]+)*$/.test(v));

/** Grava o caminho da autorização em curso. Sem armazenamento, a volta automática simplesmente não acontece. */
export function guardarRetornoOAuth(caminho: string, dono?: string): void {
  gravar("sessao", CHAVE, caminho);
  gravar("sessao", CHAVE_DONO, dono ?? "");
}

/** Entrou outra pessoa: o retorno que era de uma tela do campo de quem teve a sessão encerrada não vale para ela. */
export function descartarRetornoDeOutra(userId: string | undefined): void {
  const dono = ler("sessao", CHAVE_DONO);
  if (dono && userId && dono !== userId) consumirRetornoOAuth();
}

/** Lê e apaga o retorno (uso único). Devolve null se não há retorno, se o valor não é de autorização ou se o armazenamento falha. */
export function consumirRetornoOAuth(): string | null {
  const valor = consumir("sessao", CHAVE);
  consumir("sessao", CHAVE_DONO);
  return ehRetorno(valor) ? valor : null;
}

/** Sem a página nova depois disso, a carga foi interrompida (Esc, «Parar», resposta sem página) e a tela volta a aceitar o envio. */
export const ESPERA_DO_RETORNO_MS = 20_000;

/**
 * ROB-141: volta para a autorização, por carga inteira da página. Até a página nova chegar a tela velha continua no ar, e quem chama
 * a mantém ocupada para não aceitar um segundo envio. Só resolve se ela precisar voltar a aceitar: o navegador a restaurou («Voltar»)
 * ou a carga não aconteceu no prazo (então o retorno é guardado de novo, e o próximo envio ainda leva à autorização).
 */
export function abrirRetornoOAuth(caminho: string): Promise<void> {
  return new Promise((liberar) => {
    const restaurada = () => {
      clearTimeout(prazo);
      liberar();
    };
    const prazo = setTimeout(() => {
      window.removeEventListener("pageshow", restaurada);
      guardarRetornoOAuth(caminho);
      // a página nova só estava lenta e chegou depois do prazo: nada fica guardado para uma próxima entrada
      window.addEventListener("pagehide", () => consumirRetornoOAuth(), { once: true });
      liberar();
    }, ESPERA_DO_RETORNO_MS);
    window.addEventListener("pageshow", restaurada, { once: true });
    window.location.assign(caminho);
  });
}

/** Diz se há um retorno de autorização (OAuth, não a volta ao campo) guardado, sem apagá-lo. */
export function haRetornoOAuth(): boolean {
  return ler("sessao", CHAVE)?.startsWith(PREFIXO) === true;
}
