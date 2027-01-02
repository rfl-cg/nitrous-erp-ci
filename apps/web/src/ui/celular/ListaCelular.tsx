// A lista do celular (CEL-02): busca e filtros, linhas em grupos (data, inicial, situação) com o total de cada um,
// total da lista e paginação que carrega sozinha perto do fim (com o botão de sempre como alternativa).
// Só apresenta: quem busca, filtra e sabe o que a pessoa vê é a tela. Peças separadas, para a tela montar o que precisa.
//
// Lista longa: as linhas fora da tela não são desenhadas (`content-visibility`); a página continua sendo o documento,
// então a busca do navegador e o «voltar» seguem funcionando. Puxar para atualizar não existe aqui de propósito:
// a rolagem é a da página e o gesto é do navegador.
import { Barcode, Funnel, MagnifyingGlass, X } from "@phosphor-icons/react";
import { useEffect, useRef, type ReactNode } from "react";
import { rotuloDia } from "../../lib/datas";
import { brl } from "../../lib/format";
import { useQuandoPerto } from "../../lib/quando-perto";
import { CorpoDaLista } from "../CorpoDaLista";
import { AvisoAtualizar, type ConsultaComErro } from "../ErroCarregar";
import { CarregarMais } from "../ListaCartoes";
import { EsqueletoLista } from "./Estados";
import { agrupar, type OpcoesGrupo } from "./grupos";
import { desenharLinha, useAncoras, type ComoDesenhar } from "./linhas";
import { Secao } from "./Secao";
import "./celular.css";
import "./lista.css";

export type BuscaCelularProps = {
  rotulo: string;
  valor: string;
  aoMudar: (valor: string) => void;
  /** Abre a leitura de código (produtos). */
  aoLerCodigo?: () => void;
  /** Abre a folha de filtros. */
  aoFiltrar?: () => void;
  /** Quantos filtros estão valendo. */
  filtrosAtivos?: number;
  /** O botão de ditar a busca (o microfone das sugestões), dentro da barra. */
  ditado?: ReactNode;
  /** `data-testid` do campo. */
  testid?: string;
  /** Com os filtros na própria tela (sem folha): diz se estão à vista (`aria-expanded`). */
  filtrosAbertos?: boolean;
  /** `data-testid` do botão de filtros. */
  testidFiltrar?: string;
};

export function BuscaCelular({ rotulo, valor, aoMudar, aoLerCodigo, aoFiltrar, filtrosAtivos = 0, filtrosAbertos, ditado, testid, testidFiltrar }: BuscaCelularProps) {
  return (
    <div className="cel-busca" role="search">
      <MagnifyingGlass className="cel-busca-lupa" aria-hidden="true" />
      <input type="search" enterKeyHint="search" autoComplete="off" aria-label={rotulo} placeholder={rotulo} value={valor} onChange={(e) => aoMudar(e.target.value)} data-testid={testid} />
      {valor && (
        <button type="button" className="cel-topo-bt" aria-label="Limpar busca" onClick={() => aoMudar("")}>
          <X aria-hidden="true" />
        </button>
      )}
      {ditado}
      {aoLerCodigo && (
        <button type="button" className="cel-topo-bt" aria-label="Ler código de barras" onClick={aoLerCodigo}>
          <Barcode aria-hidden="true" />
        </button>
      )}
      {aoFiltrar && (
        <button type="button" data-testid={testidFiltrar} className={`cel-topo-bt ${filtrosAtivos ? "ativo" : ""}`} aria-label={filtrosAtivos ? `Filtros (${filtrosAtivos})` : "Filtros"} aria-expanded={filtrosAbertos} onClick={aoFiltrar}>
          <Funnel aria-hidden="true" weight={filtrosAtivos ? "fill" : "regular"} />
        </button>
      )}
    </div>
  );
}

export function TotalDaLista({ rotulo, valor }: { rotulo: string; valor: string }) {
  return (
    <p className="cel-total" data-testid="total-da-lista">
      <span>{rotulo}</span>
      <strong>{valor}</strong>
    </p>
  );
}

/** Grupos por dia («Hoje», «Ontem», «12/12/2026»). `dataDe` devolve o dia como AAAA-MM-DD (de um horário, `diaISO`). */
export const porData = <T,>(dataDe: (item: T) => string, valorDe?: (item: T) => number | string) => ({ chaveDe: dataDe, tituloDe: rotuloDia, valorDe });

export type ListaCelularProps<T> = ComoDesenhar<T> & {
  /** A consulta que alimenta a lista (`useQuery` ou `useListaPaginada`): dá o carregando e o erro. */
  consulta: ConsultaComErro;
  /** Completa «Não foi possível carregar …» («os clientes»). */
  oque: string;
  /** Nome da lista para o leitor de tela («Clientes»). */
  rotulo: string;
  itens: readonly T[];
  grupos?: Omit<OpcoesGrupo<T>, "incompleto">;
  /** Formato do total dos grupos. Padrão: dinheiro. */
  formatarTotal?: (total: number) => string;
  vazio: ReactNode;
  /** O resultado do `useListaPaginada`. */
  paginacao?: Parameters<typeof CarregarMais>[0]["lista"];
  /** Classe a mais no `<ul>` (`lp-lista` para a linha de produto). */
  classeDaLista?: string;
};

/** A partir de quantas linhas as de fora da tela deixam de ser desenhadas. */
const LONGA = 60;

export function ListaCelular<T>({ consulta, oque, rotulo, itens, chave, linha, marca, grupos, formatarTotal = brl, vazio, paginacao, classeDaLista = "" }: ListaCelularProps<T>) {
  const temMais = paginacao?.hasNextPage;

  const classe = `cel-cartao cel-lista ${itens.length > LONGA ? "longa" : ""} ${classeDaLista}`;
  const como = { chave, linha, marca };
  return (
    <CorpoDaLista q={consulta} oque={oque} carregando={<EsqueletoLista />} vazio={itens.length === 0 ? vazio : null}>
      {() => (
        <>
          <AvisoAtualizar q={consulta} />
          {grupos ? (
            agrupar(itens, { ...grupos, incompleto: temMais }).map((g) => (
              <Secao key={g.chave} titulo={g.titulo} resumo={g.total === undefined ? undefined : formatarTotal(g.total)}>
                <Linhas itens={g.itens} como={como} classe={classe} rotulo={`${rotulo}: ${g.titulo}`} />
              </Secao>
            ))
          ) : (
            <Linhas itens={itens} como={como} classe={classe} rotulo={rotulo} />
          )}
          {/* uma sentinela por página: falha ao buscar não vira repetição sem fim */}
          {paginacao && temMais && <PertoDoFim key={paginacao.carregados} aoChegar={paginacao.fetchNextPage} />}
          {paginacao && <CarregarMais lista={paginacao} />}
        </>
      )}
    </CorpoDaLista>
  );
}

/** Perto do fim da lista, pede a próxima página (uma vez); o «Carregar mais» segue como alternativa. */
function PertoDoFim({ aoChegar }: { aoChegar: () => unknown }) {
  const ref = useRef<HTMLDivElement>(null);
  const perto = useQuandoPerto(ref, "400px");
  const chamar = useRef(aoChegar);
  chamar.current = aoChegar;
  useEffect(() => {
    if (perto) void chamar.current();
  }, [perto]);
  return <div ref={ref} />;
}

function Linhas<T>({ itens, como, classe, rotulo }: { itens: readonly T[]; como: ComoDesenhar<T>; classe: string; rotulo: string }) {
  const ref = useAncoras(itens.map(como.chave));
  return (
    <ul ref={ref} className={classe} aria-label={rotulo}>
      {itens.map((item) => desenharLinha(item, como))}
    </ul>
  );
}
