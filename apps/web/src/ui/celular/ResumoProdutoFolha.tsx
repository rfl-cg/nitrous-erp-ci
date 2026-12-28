// CEL-09A: folha única de resumo do produto no celular (desenho foto-1.webp).
// Usa o molde `Folha` (`ui/celular/Folha.tsx`) e o visor `VisorFoto` (`ui/celular/VisorFoto.tsx`).
// Mostra foto grande, fotos de todas as variações, código, preço, estoque (com o nome da loja a que pertence), estoque em outras lojas,
// «Vender» (só quando quem abre sabe levar o produto ao pedido) e «Abrir ficha» conforme a permissão.
// Preço e estoque da prévia são os do contexto de quem abriu (tabela e loja) e valem sobre os do cadastro.
import { ArrowRight, ShoppingCartSimple } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { estoqueExibido } from "../../lib/estoque-cor";
import { brl } from "../../lib/format";
import { comUnidade, parseNum, qtd } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { ErroCarregar, erroDoDetalhe } from "../ErroCarregar";
import { FotoProduto } from "../FotoProduto";
import { Button, Spinner } from "../ui";
import { Folha } from "./Folha";
import { unirUnidade } from "./ProdutosPorGrupo";
import { VisorFoto, type FotoDoVisor } from "./VisorFoto";
import "./resumo-produto.css";

export type PreviaVariacaoResumo = {
  id: string;
  variacao: string;
  codigo: string;
  valor_venda?: string;
  estoque?: string;
  minimo?: string;
  foto_id?: string | null;
};

export type PreviaProdutoResumo = {
  nome: string;
  codigo: string;
  foto_id?: string | null;
  valor_venda?: string;
  estoque?: string;
  minimo?: string;
  unidade_sigla?: string;
  /** Título do estoque da prévia («Estoque na loja Centro», «Estoque em todas as lojas»). */
  estoqueRotulo?: string;
  /** Loja a que o estoque da prévia pertence; vazio quando soma todas. Sem a prévia, vale a loja atual. */
  lojaId?: string;
  possui_variacoes?: boolean;
  variacoes?: readonly PreviaVariacaoResumo[];
};

export type ResumoProdutoFolhaProps = {
  produtoId: string | null;
  variacaoInicial?: string | null;
  previa?: PreviaProdutoResumo;
  semAbrirFicha?: boolean;
  aoVender?: (produtoId: string, variacaoId?: string) => void;
  onFechar: () => void;
};

export function ResumoProdutoFolha({ produtoId, variacaoInicial, previa, semAbrirFicha, aoVender, onFechar }: ResumoProdutoFolhaProps) {
  const can = useCan();
  const { data: me } = useMe();
  const nav = useNavigate();
  const podeVerProduto = can("itens.produtos.ver");
  // sem quem leve o produto ao pedido, «Vender» abriria um pedido vazio: não é oferecido
  const podeVender = Boolean(aoVender);
  const [varId, setVarId] = useState<string>(variacaoInicial ?? "");
  const [visorIndice, setVisorIndice] = useState<number | null>(null);

  useEffect(() => {
    setVarId(variacaoInicial ?? "");
    setVisorIndice(null);
  }, [produtoId, variacaoInicial]);

  const q = useQuery({
    queryKey: ["produtos", "item", produtoId],
    enabled: Boolean(produtoId && podeVerProduto),
    queryFn: () => api.call(api.client.GET("/produtos/{id}", { params: { path: { id: produtoId! } } })),
  });
  const d = q.data;
  const lojaAtualId = me?.loja_atual?.id ?? "";

  const lojaAtualNome = me?.loja_atual?.nome ?? "";

  const nomeProduto = d?.nome ?? previa?.nome ?? "Produto";
  const unidade = d?.unidade_sigla ?? previa?.unidade_sigla ?? "";
  const fotoPrincipal = d?.fotos?.[0]?.id ?? previa?.foto_id ?? null;
  const precoPadrao = d?.precos.find((p) => p.padrao)?.valor ?? d?.precos[0]?.valor ?? d?.valor_venda ?? "";

  const variacoes = useMemo(() => {
    if (d?.possui_variacoes && d.variacoes.length) {
      return d.variacoes.map((v) => ({
        id: v.id ?? "",
        variacao: v.variacao,
        codigo: v.codigo ?? "",
        valor_venda: v.valor ?? precoPadrao,
        foto_id: v.foto_id ?? null,
        lojas: v.estoque ?? [],
      }));
    }
    if (previa?.possui_variacoes && previa.variacoes?.length) {
      return previa.variacoes.map((v) => ({ ...v, lojas: [] as { loja_id: string; loja_nome?: string; atual?: string }[] }));
    }
    return [];
  }, [d, previa, precoPadrao]);

  const ativa = variacoes.find((v) => v.id === varId) ?? variacoes[0];
  const fotoAtiva = ativa ? (ativa.foto_id ?? fotoPrincipal) : fotoPrincipal;
  const codigoAtivo = ativa?.codigo || d?.codigo || previa?.codigo || "—";

  // O preço de quem abriu (tabela da loja, do cliente ou promoção) prevalece; o leitor de código só conhece o do código lido.
  const previaVar = ativa ? previa?.variacoes?.find((v) => v.id === ativa.id) : undefined;
  const precoDaPrevia = !ativa ? previa?.valor_venda : (previaVar?.valor_venda ?? (!previa?.variacoes && ativa.id === variacaoInicial ? previa?.valor_venda : undefined));
  const precoAtivo = precoDaPrevia || ativa?.valor_venda || precoPadrao || previa?.valor_venda || "";

  // O estoque também: loja, número e título são os do contexto de quem abriu; sem contexto, a loja atual («—» quando não há registro).
  const lojaDoEstoque = previa?.lojaId ?? lojaAtualId;
  const estoqueDaPrevia = ativa ? previaVar?.estoque : previa?.estoque;
  const registros: readonly { loja_id: string; atual?: string; minimo?: string }[] = ativa ? ativa.lojas : (d?.lojas ?? []);
  // loja vazia é «todas»: soma os registros do cadastro
  const doCadastro = registros.filter((l) => (!lojaDoEstoque || l.loja_id === lojaDoEstoque) && l.atual !== undefined && l.atual !== "");
  const somar = (campo: "atual" | "minimo") => String(doCadastro.reduce((t, l) => t + parseNum(l[campo] ?? "0"), 0));
  const estoqueAtivo = estoqueDaPrevia || (doCadastro.length ? somar("atual") : "");
  const minimoAtivo = (ativa ? previaVar?.minimo : previa?.minimo) ?? somar("minimo");
  const estoque = estoqueAtivo === "" ? null : estoqueExibido(estoqueAtivo, minimoAtivo, unidade);
  const rotuloEstoque = previa?.estoqueRotulo ?? (lojaAtualNome ? `Estoque na loja ${lojaAtualNome}` : "Estoque");

  const outrasLojas = useMemo(() => {
    const origem = ativa ? ativa.lojas : (d?.lojas ?? []);
    return origem.filter((l) => l.loja_id !== lojaDoEstoque && l.atual !== undefined && l.atual !== "");
  }, [ativa, d, lojaDoEstoque]);
  // com o número somando todas as lojas, a lista é a divisão dele
  const tituloOutras = lojaDoEstoque ? "Estoque em outras lojas" : "Estoque por loja";

  // Monta a galeria do visor: variações (quando existem) ou todas as fotos cadastradas do produto.
  const fotosVisor = useMemo<FotoDoVisor[]>(() => {
    if (variacoes.length > 0) {
      const lista: FotoDoVisor[] = [];
      for (const v of variacoes) {
        const fid = v.foto_id ?? fotoPrincipal;
        if (fid) lista.push({ id: fid, titulo: v.variacao, subtitulo: nomeProduto });
      }
      if (lista.length > 0) return lista;
    }
    if (d?.fotos?.length) {
      return d.fotos.map((f) => ({ id: f.id, titulo: nomeProduto }));
    }
    if (fotoPrincipal) return [{ id: fotoPrincipal, titulo: nomeProduto }];
    return [];
  }, [variacoes, d, fotoPrincipal, nomeProduto]);

  const abrirFotoAtual = () => {
    if (!fotoAtiva || !fotosVisor.length) return;
    const idx = ativa ? variacoes.filter((v) => v.foto_id ?? fotoPrincipal).findIndex((v) => v.id === ativa.id) : 0;
    setVisorIndice(idx >= 0 ? idx : 0);
  };

  const irVender = () => {
    if (!produtoId) return;
    onFechar();
    aoVender?.(produtoId, ativa?.id);
  };

  const abrirFicha = () => {
    if (!produtoId) return;
    onFechar();
    void nav({ to: `/itens/produtos/${produtoId}` });
  };

  const temRodape = Boolean(produtoId && (podeVender || (!semAbrirFicha && podeVerProduto)));

  return (
    <>
      <Folha
        aberta={Boolean(produtoId)}
        titulo={unirUnidade(nomeProduto)}
        onFechar={onFechar}
        rodape={
          temRodape ? (
            <div className="cel-rp-pe">
              {podeVender && (
                <Button type="button" className="cel-bt alto" onClick={irVender} data-testid="resumo-produto-vender">
                  <ShoppingCartSimple aria-hidden="true" />
                  Vender
                </Button>
              )}
              {!semAbrirFicha && podeVerProduto && (
                <Button type="button" className="cel-bt primary alto" onClick={abrirFicha} data-testid="resumo-produto-ficha">
                  <ArrowRight aria-hidden="true" />
                  Abrir ficha
                </Button>
              )}
            </div>
          ) : undefined
        }
      >
        {!previa && q.isLoading ? (
          <Spinner />
        ) : !previa && erroDoDetalhe(q) ? (
          <ErroCarregar q={q} oque="o resumo do produto" />
        ) : (
          <div className="cel-rp" data-testid="resumo-produto">
            <button
              type="button"
              className="cel-rp-foto"
              aria-label={`Ampliar a foto de ${ativa ? `${nomeProduto} ${ativa.variacao}` : nomeProduto}`}
              disabled={!fotoAtiva}
              onClick={abrirFotoAtual}
              data-testid="resumo-produto-foto"
            >
              <FotoProduto id={fotoAtiva} nome="" w={640} reserva={320} cheia />
            </button>

            {variacoes.length > 0 && (
              <div className="cel-rp-vars" role="group" aria-label="Variações do produto">
                {variacoes.map((v) => (
                  <button
                    type="button"
                    key={v.id}
                    className="cel-rp-var"
                    aria-pressed={v.id === ativa?.id}
                    onClick={() => setVarId(v.id)}
                    data-testid="resumo-produto-variacao"
                  >
                    <span className="cel-rp-var-box">
                      <FotoProduto id={v.foto_id ?? fotoPrincipal} nome="" w={96} />
                    </span>
                    <span>{v.variacao}</span>
                  </button>
                ))}
              </div>
            )}

            {ativa && <h3 className="cel-rp-sub">{unirUnidade(ativa.variacao)}</h3>}

            <dl className="cel-rp-nums">
              <div>
                <dt>Código</dt>
                <dd className="mono">{codigoAtivo}</dd>
              </div>
              <div>
                <dt>Preço</dt>
                <dd>{precoAtivo ? brl(precoAtivo) : "—"}</dd>
              </div>
              <div className="fim">
                <dt>{rotuloEstoque}</dt>
                <dd data-tom={estoque?.tom}>
                  {estoque?.texto ?? "—"}
                  {estoque?.baixo && <span className="sr-only"> (estoque baixo)</span>}
                </dd>
              </div>
            </dl>

            {outrasLojas.length > 0 && (
              <section className="cel-rp-outras" aria-label={tituloOutras}>
                <h3>{tituloOutras}</h3>
                <ul className="cel-rp-lojas">
                  {outrasLojas.map((l) => (
                    <li key={l.loja_id}>
                      <span>{l.loja_nome}</span>
                      <strong>{comUnidade(qtd(l.atual ?? "0"), unidade)}</strong>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            {previa && erroDoDetalhe(q) && <ErroCarregar q={q} compacto oque="o estoque em outras lojas" />}
          </div>
        )}
      </Folha>
      {visorIndice !== null && <VisorFoto fotos={fotosVisor} indiceInicial={visorIndice} onFechar={() => setVisorIndice(null)} />}
    </>
  );
}
