// DUP-219: o corpo de uma lista tem quatro degraus (carregando → erro → vazio → conteúdo), e cada tela escrevia a escada à mão
// (`q.isLoading ? <Spinner /> : estadoDaLista(q, false) === "erro" ? <ErroCarregar q={q} oque="…" /> : … `). Aqui ela mora uma vez só.
// O `AvisoAtualizar` (a faixa de «não foi possível atualizar») fica fora: cada tela o põe onde está hoje, porque a posição muda.
import type { ReactNode } from "react";
import { ErroCarregar, estadoDaLista, type ConsultaComErro } from "./ErroCarregar";
import { Spinner } from "./ui";

/**
 * - carregando: `carregando` (ou o `Spinner`);
 * - erro sem dado em cache: `ErroCarregar` com «Tentar de novo» (`oque` completa o título: «Não foi possível carregar os boletos»);
 * - `vazio` (um nó já decidido pela tela, ex.: `itens.length === 0 ? <Empty … /> : null`): vale quando verdadeiro;
 * - senão, `children`.
 * `children` em JSX é avaliado a cada render, mesmo carregando ou com erro: o que ler a lista (`lista.data`) precisa aguentar a falta dela
 * (`lista.data?.items ?? []`, nunca `lista.data!`). Quando montar o corpo é pesado ou depende de dado que só existe pronto, passe uma
 * função (`{() => …}`): ela só roda no degrau «conteúdo».
 */
export function CorpoDaLista({ q, oque, vazio, carregando, children }: { q: ConsultaComErro; oque: string; vazio?: ReactNode; carregando?: ReactNode; children?: ReactNode | (() => ReactNode) }) {
  if (q.isLoading) return <>{carregando ?? <Spinner />}</>;
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque={oque} />;
  if (vazio) return <>{vazio}</>;
  return <>{typeof children === "function" ? children() : children}</>;
}
