// CEL-09A: peças compartilhadas de Produtos por grupo (coluna fixa de grupos, linha de produto e variações no lugar).
// Extraídas de `pages/campo/celular/CatalogoCelular.tsx` para haver UMA só coluna de grupos e UMA só linha no projeto:
// usadas pelo Catálogo do vendedor (com quantidade na linha e uso sem sinal) e por Produtos (com ficha e resumo).
import { CaretDown } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { FotoProduto } from "../FotoProduto";
import "./produtos-por-grupo.css";

/** Mantém número e unidade juntos na quebra de linha («500\u00a0ml», «2\u00a0L», «400\u00a0g»). */
export function unirUnidade(texto: string): string {
  return texto.replace(/(\d)\s+(ml|l|g|kg|un|cm|mm|m|cx|pct)\b/gi, "$1\u00a0$2");
}

export type GrupoDaColuna = {
  chave: string;
  nome: string;
  fotoId?: string | null;
  /** Contagem sobre o item (ex.: unidades no pedido no catálogo do vendedor). */
  selo?: number;
  seloTexto?: string;
};

/** Coluna fixa de grupos à esquerda: foto do primeiro produto com foto (ou ícone de pacote) e nome em ordem alfabética. */
export function ColunaGrupos({
  grupos,
  escolhido,
  aoEscolher,
  testidItem,
  testidSelo,
}: {
  grupos: readonly GrupoDaColuna[];
  escolhido: string;
  aoEscolher: (chave: string) => void;
  testidItem?: string;
  testidSelo?: string;
}) {
  return (
    <nav className="cel-pg-grupos" aria-label="Grupos de produtos">
      {grupos.map((g) => (
        <button
          type="button"
          key={g.chave}
          className="cel-pg-grupo"
          aria-pressed={g.chave === escolhido}
          onClick={() => aoEscolher(g.chave)}
          data-testid={testidItem}
        >
          <FotoProduto id={g.fotoId} nome="" />
          <span className="cel-pg-grupo-nome">{g.nome}</span>
          {g.selo ? (
            <span className="cel-pg-grupo-selo" data-testid={testidSelo}>
              {g.selo}
              {g.seloTexto ? <span className="sr-only"> {g.seloTexto}</span> : null}
            </span>
          ) : null}
        </button>
      ))}
    </nav>
  );
}

export type ColunaGrupoItem = {
  titulo: string;
  valor: ReactNode;
  tom?: "aviso" | "perigo" | "ok" | "mudo";
  fim?: boolean;
};

export function ColunasGrupo({ colunas }: { colunas: readonly (ColunaGrupoItem | false | null | undefined)[] }) {
  const visiveis = colunas.filter((c): c is ColunaGrupoItem => !!c);
  if (!visiveis.length) return null;
  return (
    <dl className="cel-pg-cols">
      {visiveis.map((c) => (
        <div key={c.titulo} className={c.fim ? "fim" : undefined}>
          <dt>{c.titulo}</dt>
          <dd data-tom={c.tom}>{c.valor}</dd>
        </div>
      ))}
    </dl>
  );
}

export type LinhaProdutoGrupoProps = {
  fotoId?: string | null;
  nomeTexto: string;
  nome: ReactNode;
  secundaria?: ReactNode;
  colunas: readonly (ColunaGrupoItem | false | null | undefined)[];
  /** Controle à direita (Stepper, «+» ou seta de variações). */
  controle?: ReactNode;
  /** Mantém o controle em linha própria abaixo dos números (catálogo do vendedor). */
  controleEmLinha?: boolean;
  /** Quando há variações, `expandida` destaca o nome e a seta gira. */
  expandida?: boolean;
  /** Toque na foto (só ativa quando há fotoId). */
  aoTocarFoto?: () => void;
  /** Toque no corpo do produto (abre resumo ou alterna variações). */
  aoTocar?: () => void;
  /** Rótulo acessível do toque no corpo. */
  rotuloTocar?: string;
  /** Variações renderizadas no lugar quando expandida. */
  variacoes?: ReactNode;
  /** Conteúdo extra abaixo (ex.: alternativas no catálogo). */
  extra?: ReactNode;
  testid?: string;
  itemId?: string;
};

export function LinhaProdutoGrupo({
  fotoId,
  nomeTexto,
  nome,
  secundaria,
  colunas,
  controle,
  controleEmLinha,
  expandida,
  aoTocarFoto,
  aoTocar,
  rotuloTocar,
  variacoes,
  extra,
  testid,
  itemId,
}: LinhaProdutoGrupoProps) {
  const podeFoto = Boolean(fotoId && aoTocarFoto);
  return (
    <li className={`cel-pg-item ${expandida ? "expandida" : ""}`} data-testid={testid} data-item={itemId}>
      <button
        type="button"
        className="cel-pg-foto-bt"
        aria-label={`Ampliar a foto de ${nomeTexto}`}
        disabled={!podeFoto}
        onClick={podeFoto ? aoTocarFoto : undefined}
      >
        <FotoProduto id={fotoId} nome="" />
      </button>
      <div className="cel-pg-corpo">
        <div className="cel-pg-topo-linha">
          {aoTocar ? (
            <button
              type="button"
              className="cel-pg-nome-bt"
              aria-label={rotuloTocar ?? `Abrir ${nomeTexto}`}
              onClick={aoTocar}
            >
              <span className="cel-pg-nome">{nome}</span>
              {secundaria ? <span className="cel-pg-sec">{secundaria}</span> : null}
            </button>
          ) : (
            <div className="cel-pg-nome-bt">
              <span className="cel-pg-nome">{nome}</span>
              {secundaria ? <span className="cel-pg-sec">{secundaria}</span> : null}
            </div>
          )}
        </div>
        <div className={`cel-pg-pe ${controleEmLinha ? "controle-linha" : ""}`}>
          <ColunasGrupo colunas={colunas} />
          {controle ? <div className="cel-pg-controle">{controle}</div> : null}
        </div>
      </div>
      {variacoes}
      {extra ? <div className="cel-pg-extra">{extra}</div> : null}
    </li>
  );
}

/** Botão padrão de abrir/fechar variações no lugar. */
export function BotaoExpandirVariacoes({
  expandida,
  rotulo,
  selo,
  comBorda,
  aoTocar,
}: {
  expandida: boolean;
  rotulo: string;
  selo?: ReactNode;
  comBorda?: boolean;
  aoTocar: () => void;
}) {
  return (
    <button
      type="button"
      className={`cel-pg-abre ${comBorda ? "com-borda" : ""}`}
      aria-expanded={expandida}
      aria-label={rotulo}
      onClick={aoTocar}
    >
      {selo}
      <CaretDown className="ic" aria-hidden="true" />
    </button>
  );
}

export function ListaVariacoesGrupo({ rotulo, children }: { rotulo: string; children: ReactNode }) {
  return (
    <ul className="cel-pg-vars" aria-label={rotulo}>
      {children}
    </ul>
  );
}

export function LinhaVariacaoGrupo({
  fotoId,
  mostrarFoto = true,
  nome,
  colunas,
  controle,
  controleEmLinha,
  aoTocarFoto,
  aoTocar,
  testid,
}: {
  fotoId?: string | null;
  mostrarFoto?: boolean;
  nome: string;
  colunas: readonly (ColunaGrupoItem | false | null | undefined)[];
  controle?: ReactNode;
  controleEmLinha?: boolean;
  aoTocarFoto?: () => void;
  aoTocar?: () => void;
  testid?: string;
}) {
  const podeFoto = Boolean(fotoId && aoTocarFoto);
  return (
    <li className={`cel-pg-var ${mostrarFoto ? "" : "sem-foto"}`} data-testid={testid}>
      {mostrarFoto && (
        <button
          type="button"
          className="cel-pg-foto-bt"
          aria-label={`Ampliar a foto de ${nome}`}
          disabled={!podeFoto}
          onClick={podeFoto ? aoTocarFoto : undefined}
        >
          <FotoProduto id={fotoId} nome="" />
        </button>
      )}
      <div className="cel-pg-var-corpo">
        {aoTocar && !controle ? (
          <button type="button" className="cel-pg-var-bt" onClick={aoTocar}>
            <span className="cel-pg-var-nome">{unirUnidade(nome)}</span>
            <ColunasGrupo colunas={colunas} />
          </button>
        ) : (
          <>
            {aoTocar ? (
              <button type="button" className="cel-pg-var-bt" onClick={aoTocar}>
                <span className="cel-pg-var-nome">{unirUnidade(nome)}</span>
              </button>
            ) : (
              <span className="cel-pg-var-nome">{unirUnidade(nome)}</span>
            )}
            <div className={`cel-pg-pe ${controleEmLinha ? "controle-linha" : ""}`}>
              <ColunasGrupo colunas={colunas} />
              {controle ? <div className="cel-pg-controle">{controle}</div> : null}
            </div>
          </>
        )}
      </div>
    </li>
  );
}
