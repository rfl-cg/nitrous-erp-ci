// Estado de uma tela que tem uma vista própria no celular. A troca de largura (janela estreitada, aparelho girado, zoom) troca a
// vista e desmonta a anterior; o que o usuário escolheu ou digitou mora aqui, acima das duas, e sobrevive à troca. Sem isso o
// computador perderia o que antes mantinha ao estreitar a janela (filtros, seleção, janela aberta, texto digitado).
import { createContext, Suspense, useContext, useEffect, useState, type ReactNode } from "react";
import { useModoUI } from "../shell/modo-ui";
import { Spinner } from "../ui/ui";
import { rodarUmaVez, type GuardaAcao } from "./acao-unica";
import { criarIntencao } from "./idempotencia";
import { lojaDoToken, temSemSalvar } from "./loja-da-tela";
import { session, useMe } from "./session";
import { criarArmazem, useArmazem, type Armazem } from "./store-externo";
import { depsDaChave } from "./useReiniciarAoTrocar";

type Mapa = Map<string, Armazem<unknown>>;

const Contexto = createContext<Mapa | null>(null);

/**
 * De quem é o que está guardado: pessoa e empresa. Outra pessoa ou empresa começa em branco, menos com algo digitado e não salvo
 * (outra aba trocou de empresa: o aviso diz que o conteúdo foi mantido). Trocar de loja mantém filtros e janelas, como as telas
 * sempre fizeram; «Trocar e descartar» recria a tela inteira (`telaZerada`).
 * Com a página recém-aberta o «quem sou eu» ainda não respondeu: a pessoa que passa a ser conhecida não é outra, e o que a tela já
 * buscou (a venda do link da devolução) continua. Vale a última conhecida, então sair e entrar com outra pessoa zera.
 */
function useGuardaDaTela(): Mapa {
  const empresa = lojaDoToken(session.token).empresa;
  const pessoaAgora = useMe().data?.user_id ?? "";
  const [guarda, setGuarda] = useState(() => ({ empresa, pessoa: pessoaAgora, mapa: new Map() as Mapa }));
  const pessoa = pessoaAgora || guarda.pessoa;
  if (guarda.empresa === empresa && guarda.pessoa === pessoa) return guarda.mapa;
  const outraPessoa = guarda.empresa !== empresa || (guarda.pessoa !== "" && guarda.pessoa !== pessoa);
  const mapa: Mapa = outraPessoa && !temSemSalvar() ? new Map() : guarda.mapa;
  setGuarda({ empresa, pessoa, mapa });
  return mapa;
}

// Telas que já saíram (outra rota, outra pessoa). A troca de vista não conta: o estado fica acima das duas.
const fechadas = new WeakSet<Mapa>();

/** Guarda o estado das telas de dentro. Dentro de outro `EstadoDaTela`, vale o de fora (que não é desmontado na troca). */
export function EstadoDaTela({ children }: { children: ReactNode }) {
  const deFora = useContext(Contexto);
  const proprio = useGuardaDaTela();
  useEffect(() => {
    fechadas.delete(proprio);
    return () => void fechadas.add(proprio);
  }, [proprio]);
  return <Contexto.Provider value={deFora ?? proprio}>{children}</Contexto.Provider>;
}

/** As duas vistas da mesma tela: a do celular (carregada sob demanda) e a do computador e tablet, com o estado em comum. */
export function VistaPorModo({ celular, mesa }: { celular: ReactNode; mesa: ReactNode }) {
  const modo = useModoUI();
  return <EstadoDaTela>{modo === "celular" ? <Suspense fallback={<Spinner />}>{celular}</Suspense> : mesa}</EstadoDaTela>;
}

/**
 * Como o `useState`, mas o valor fica no `EstadoDaTela` sob `chave` (a mesma nas duas vistas). Fora dele vale só para o componente.
 * Um `set` chamado pela vista que já saiu (resposta que chega depois da troca) aparece na vista atual.
 */
export function useEstadoDaTela<T>(chave: string, inicial: T | (() => T)): [T, Armazem<T>["definir"]] {
  const doContexto = useContext(Contexto);
  const [proprio] = useState<Mapa>(() => new Map());
  const mapa = doContexto ?? proprio;
  let armazem = mapa.get(chave) as Armazem<T> | undefined;
  if (!armazem) {
    armazem = criarArmazem<T>(typeof inicial === "function" ? (inicial as () => T)() : inicial);
    mapa.set(chave, armazem as Armazem<unknown>);
  }
  return [useArmazem(armazem), armazem.definir];
}

/** Diz, na hora da chamada, se a tela ainda está aberta: quem esperou uma resposta confere antes de gravar o que foi pedido. */
export function useTelaAberta() {
  const mapa = useContext(Contexto);
  return () => !mapa || !fechadas.has(mapa);
}

/** `useReiniciarAoTrocar` para o estado da tela: roda na primeira vez, quando `chave` muda e quando o estado é zerado (outra pessoa ou empresa), não quando só a vista troca. */
export function useReiniciarNaTela(nome: string, chave: unknown, reiniciar: () => void) {
  const [marca] = useEstadoDaTela<{ anterior: readonly unknown[] | null }>(`reinicio:${nome}`, () => ({ anterior: null }));
  useEffect(() => {
    const atual = depsDaChave(chave);
    const antes = marca.anterior;
    if (antes && antes.length === atual.length && atual.every((x, i) => Object.is(x, antes[i]))) return;
    marca.anterior = atual;
    reiniciar();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só a chave (e o estado zerado) dispara, como em useReiniciarAoTrocar
  }, [...depsDaChave(chave), marca]);
}

/** `useIntencao` para o estado da tela: a troca de vista não gera uma `Idempotency-Key` nova para o mesmo envio. */
export function useIntencaoDaTela(nome: string) {
  return useEstadoDaTela<ReturnType<typeof criarIntencao>>(`intencao:${nome}`, criarIntencao)[0];
}

/**
 * Uma intenção por registro, para a ação de linha (como «Gerar agora»): a resposta perdida de um registro continua com a chave
 * dele mesmo que outro seja enviado no meio. A assinatura fica só com o id: dado do servidor muda quando a lista é relida.
 */
export function useIntencoesDaTela(nome: string) {
  const [porId] = useEstadoDaTela(`intencoes:${nome}`, () => new Map<string, ReturnType<typeof criarIntencao>>());
  return (id: string) => {
    let intencao = porId.get(id);
    if (!intencao) porId.set(id, (intencao = criarIntencao()));
    return intencao;
  };
}

/**
 * `useAcaoUnica` com a trava no estado da tela: o envio em andamento continua travando o botão depois de a vista trocar
 * (aparelho girado), e a outra vista não manda o mesmo pedido de novo. Não ponha pergunta de confirmação dentro da ação:
 * a janela some junto com a vista e a trava não voltaria.
 */
export function useAcaoUnicaDaTela<A extends unknown[]>(nome: string, acao: (...a: A) => Promise<void>) {
  const [guarda] = useEstadoDaTela<GuardaAcao>(`envio:${nome}:guarda`, () => ({ emAndamento: false }));
  const [ocupado, setOcupado] = useEstadoDaTela(`envio:${nome}:ocupado`, false);
  const executar = async (...a: A) => {
    await rodarUmaVez(guarda, () => acao(...a), { aoMudar: setOcupado });
  };
  return { executar, ocupado };
}

/**
 * Texto em digitação que tem dono (a pergunta ou a conversa): outro dono começa em branco, e a resposta do servidor que chega
 * depois só limpa o rascunho do mesmo dono com o mesmo texto enviado, nunca o de outra conversa.
 */
export function useRascunhoDaTela(nome: string, dono: string) {
  const [rascunho, setRascunho] = useEstadoDaTela(nome, { de: dono, texto: "" });
  useReiniciarNaTela(nome, dono, () => setRascunho({ de: dono, texto: "" }));
  const texto = rascunho.de === dono ? rascunho.texto : "";
  const setTexto = (novo: string) => setRascunho({ de: dono, texto: novo });
  const limparEnviado = (enviado: string) =>
    setRascunho((atual) => (atual.de === dono && atual.texto.trim() === enviado.trim() ? { de: dono, texto: "" } : atual));
  return [texto, setTexto, limparEnviado] as const;
}
