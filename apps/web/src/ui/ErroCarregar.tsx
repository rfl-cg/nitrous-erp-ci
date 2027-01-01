// ROB-20: a requisição de uma lista falhou (rede, 500). Sem isto a tela caía no estado vazio («Nenhum…») e a pessoa achava que perdeu os dados.
// `estadoDaLista` decide qual dos quatro estados mostrar; `ErroCarregar` é o erro (com «Tentar de novo») e `AvisoAtualizar` a faixa
// pequena para quando a atualização falha mas a lista antiga continua na tela.
import { Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { codigoDoErroApi, ehNaoEncontrado, ehSemPermissao, msgErroLeitura } from "../lib/erro";
import { CodigoDoErro } from "./CodigoDoErro";
import { Empty } from "./ui";

export type EstadoLista = "carregando" | "erro" | "vazio" | "ok";

type ConsultaLista = { isLoading: boolean; isError: boolean; data: unknown };
type ConsultaRefazivel = { error: unknown; refetch: () => unknown };
/** O que os componentes daqui leem de um `useQuery` (para quem repassa a consulta inteira a uma lista comum). */
export type ConsultaComErro = ConsultaLista & ConsultaRefazivel;

/** `vazio` = a lista carregada não tem itens. Erro só quando não há dado em cache (com dado, a lista continua e vale o `AvisoAtualizar`). */
export function estadoDaLista(q: ConsultaLista, vazio: boolean): EstadoLista {
  if (q.isLoading) return "carregando";
  if (q.isError && q.data === undefined) return "erro";
  return vazio ? "vazio" : "ok";
}

/** Tela de detalhe: a leitura falhou sem dado em cache e não foi 404 (o 404 segue no «… não encontrado» com «Voltar»; TD-ERRO-LISTAS-b). */
export function erroDoDetalhe(q: ConsultaLista & { error: unknown }): boolean {
  return estadoDaLista(q, false) === "erro" && !ehNaoEncontrado(q.error);
}

/** Tela de detalhe ou de edição: a leitura deu 404 sem dado em cache. É o par de `erroDoDetalhe`: os dois nunca valem juntos (UX-30). */
export function detalheNaoEncontrado(q: ConsultaLista & { error: unknown }): boolean {
  return estadoDaLista(q, false) === "erro" && ehNaoEncontrado(q.error);
}

/**
 * «… não encontrado» com «Voltar», para a ficha e para o formulário de edição de um cadastro que não existe (link velho, cadastro de
 * outra empresa). Sem isto a edição girava sem fim ou abria vazia, como se fosse cadastro novo (UX-30).
 */
export function NaoEncontrado({ titulo, text, voltar }: { titulo: string; text?: string; voltar: string }) {
  return <Empty title={titulo} text={text} action={<Link to={voltar} className="btn">Voltar</Link>} />;
}

/** Motivo curto para a pessoa: sem rede, a mensagem da API ou, de resto, o padrão (o título já diz o que houve). */
function motivo(e: unknown): string {
  return msgErroLeitura(e, "Tente novamente em instantes.");
}

/**
 * `compacto` (UX-32): uma linha com «Tentar de novo», para a caixa que cabe dentro de outra tela (a alçada da compra, o grupo
 * econômico, o quadro de implantação do Painel). `titulo` troca o texto inteiro da linha; sem ele, «Não foi possível carregar <oque>».
 */
export function ErroCarregar({ q, oque, compacto, titulo }: { q: ConsultaRefazivel; oque?: string; compacto?: boolean; titulo?: string }) {
  if (compacto) return <FaixaErro refazer={() => void q.refetch()} texto={titulo ?? `Não foi possível carregar ${oque ?? ""}`.trim()} testid="erro-carregar-compacto" />;
  return (
    <div className="erro-carregar" role="alert">
      <Empty
        icon={<Warning className="ic" />}
        title={oque ? `Não foi possível carregar ${oque}` : "Não foi possível carregar"}
        text={motivo(q.error)}
        action={<button type="button" className="btn" onClick={() => void q.refetch()}>Tentar novamente</button>}
      />
      <CodigoDoErro codigo={codigoDoErroApi(q.error)} />
    </div>
  );
}

/** Faixa pequena de erro com «Tentar de novo» (a da lista desatualizada, a das opções de um campo e a do desafio do cadastro). */
export function FaixaErro({ refazer, texto, testid }: { refazer: () => void; texto: string; testid?: string }) {
  return (
    <div className="alert dan aviso-atualizar" role="alert" data-testid={testid}>
      <Warning className="ic" />
      <span>{texto}</span>
      {/* `aria-label`: dentro de um `Field` (que é `<label>`) o botão tomaria o texto do rótulo como nome */}
      <button type="button" className="lnk" aria-label="Tentar novamente" onClick={refazer}>Tentar novamente</button>
    </div>
  );
}

/** Falha ao atualizar com a lista antiga na tela: não troca a lista por erro, só avisa. */
export function AvisoAtualizar({ q }: { q: ConsultaRefazivel & { isError: boolean; data: unknown } }) {
  if (!q.isError || q.data === undefined) return null;
  return <FaixaErro refazer={() => void q.refetch()} texto="Não foi possível atualizar. Os dados abaixo podem estar desatualizados." />;
}

/**
 * As opções de um campo falharam sem dado em cache e não por falta de permissão: é quando `ErroOpcoes` aparece. Quem esconde o campo
 * sem opções usa isto para mostrá-lo com o erro, em vez de sumir como se não houvesse opção (TD-ERRO-LISTAS-d e -e).
 */
export const opcoesFalharam = (q: { isError: boolean; data: unknown; error: unknown }) => q.isError && q.data === undefined && !ehSemPermissao(q.error);

/** O que `ErroOpcoes` e `ErroApoio` leem de um `useQuery`: a consulta que alimenta um campo ou filtro. */
export type ConsultaApoio = ConsultaRefazivel & { isError: boolean; data: unknown };

/** «a, b e c» (UX-45): junta os nomes com vírgula e «e» antes do último. */
const juntarNomes = (nomes: readonly string[]) => (nomes.length < 2 ? (nomes[0] ?? "") : `${nomes.slice(0, -1).join(", ")} e ${nomes[nomes.length - 1]}`);

/**
 * UX-45: as consultas de apoio de uma tela (lojas, plano de contas, centros de custo…) num aviso só. Recebe pares
 * `[consulta, "o plano de contas"]`; some quando nenhuma falhou (mesma regra de `opcoesFalharam`: sem dado em cache e não 403); quando
 * alguma falhou mostra **uma** faixa «Não foi possível carregar o plano de contas e os centros de custo.», e o «Tentar de novo» refaz
 * só as que falharam; consultas com o mesmo nome (os cinco totais de uma tela) saem uma vez só no texto. Uma faixa por consulta seria barulho: as telas do financeiro pedem 4 ou 5 apoios de uma vez. Põe-se no alto da
 * tela (ou do formulário); o `data-testid` é `erro-opcoes`, o mesmo da faixa de uma consulta só (`ErroOpcoes`).
 */
export function ErroApoio({ consultas }: { consultas: ReadonlyArray<readonly [ConsultaApoio, string]> }) {
  const falhas = consultas.filter(([q]) => opcoesFalharam(q));
  if (!falhas.length) return null;
  return <FaixaErro refazer={() => falhas.forEach(([q]) => void q.refetch())} texto={`Não foi possível carregar ${juntarNomes([...new Set(falhas.map(([, oque]) => oque))])}.`} testid="erro-opcoes" />;
}

/**
 * As opções de um campo (situações, canais, motivos…) nunca carregaram: sem isto o campo aparece vazio, como se não houvesse opção
 * (TD-ERRO-LISTAS-b). Com opções em cache não mostra nada: o campo segue com elas; sem permissão (403) também não, como antes.
 * `compacto`: célula estreita de grade (a linha da venda ou da compra), onde a faixa não cabe e se repetiria a cada linha; vira só
 * o «Tentar de novo» pequeno, com a mensagem no rótulo acessível e no `title` (TD-ERRO-LISTAS-d).
 */
export function ErroOpcoes({ q, oque, compacto }: { q: ConsultaApoio; oque: string; compacto?: boolean }) {
  if (!opcoesFalharam(q)) return null;
  if (compacto) {
    const texto = `Não foi possível carregar ${oque}.`;
    return (
      <button type="button" className="erro-opcoes-compacto" onClick={() => void q.refetch()} aria-label={`${texto} Tentar novamente`} title={texto} data-testid="erro-opcoes">
        <Warning className="ic" />
        Tentar novamente
      </button>
    );
  }
  return <ErroApoio consultas={[[q, oque]]} />;
}
