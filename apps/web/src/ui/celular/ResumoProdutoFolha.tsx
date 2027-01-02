// CEL-09A: folha única de resumo do produto no celular (desenho foto-1.webp).
// Usa o molde `Folha` (`ui/celular/Folha.tsx`) e o visor `VisorFoto` (`ui/celular/VisorFoto.tsx`).
// Mostra foto grande, fotos de todas as variações, código, preço, estoque (com o nome da loja a que pertence), estoque em outras lojas,
// «Vender» (só quando quem abre sabe levar o produto ao pedido) e «Abrir ficha» conforme a permissão.
// A linha que abriu a folha decide o preço, a promoção, o estoque e a loja: a prévia traz o que ela mostrou, e o cadastro só
// completa o saldo das outras lojas. Aberta pela linha de um produto com variações, a folha mostra o produto, sem variação marcada.
import { ArrowRight, ShoppingCartSimple } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useMemo, type ReactNode } from "react";
import { useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { estoqueExibido } from "../../lib/estoque-cor";
import { brl } from "../../lib/format";
import { comUnidade, parseNum, qtd } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { ErroCarregar, erroDoDetalhe } from "../ErroCarregar";
import { FotoProduto } from "../FotoProduto";
import { Button, Spinner } from "../ui";
import { Folha } from "./Folha";
import { unirUnidade } from "./ProdutosPorGrupo";
import { galeriaDeVariacoes, useVisorDaTela, VisorFoto, VISOR_DO_RESUMO, type FotoDoVisor } from "./VisorFoto";
import "./resumo-produto.css";

/** Célula pronta da linha, para o que um número não diz (promoção, «Vencido»): quando vem, a folha mostra a mesma. */
type CelulasDaLinha = { precoNaLinha?: ReactNode; estoqueNaLinha?: ReactNode };

export type PreviaVariacaoResumo = CelulasDaLinha & {
  id: string;
  variacao: string;
  codigo: string;
  valor_venda?: string;
  estoque?: string;
  minimo?: string;
  foto_id?: string | null;
};

export type PreviaProdutoResumo = CelulasDaLinha & {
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
  aoVender?: (produtoId: string, variacaoId: string | undefined, nome: string) => void;
  /** Junto do «Vender»: em que pedido o item vai entrar. */
  avisoVender?: string;
  onFechar: () => void;
};

type SaldoDaLoja = { loja_id: string; loja_nome?: string; atual?: string; minimo?: string };

/** Saldo do produto com variações: a soma delas em cada loja (o registro do produto não guarda saldo). */
function somarPorLoja(registros: readonly SaldoDaLoja[]): SaldoDaLoja[] {
  const porLoja = new Map<string, SaldoDaLoja>();
  for (const r of registros) {
    if (r.atual === undefined || r.atual === "") continue;
    const soma = porLoja.get(r.loja_id);
    const somar = (campo: "atual" | "minimo") => String(parseNum(soma?.[campo] ?? "0") + parseNum(r[campo] ?? "0"));
    porLoja.set(r.loja_id, { ...r, atual: somar("atual"), minimo: somar("minimo") });
  }
  return [...porLoja.values()];
}

/** «Vender» com o aviso de em que pedido o item entra: do resumo e da ficha do produto simples. Fica dentro de `.cel-rp-pe`. */
export function BotaoVender({ aviso, aoTocar }: { aviso?: string; aoTocar: () => void }) {
  return (
    <>
      {aviso && (
        <p className="cel-rp-aviso" data-testid="resumo-produto-cliente">
          {aviso}
        </p>
      )}
      <Button type="button" className="cel-bt alto" onClick={aoTocar} data-testid="resumo-produto-vender">
        <ShoppingCartSimple aria-hidden="true" />
        Vender
      </Button>
    </>
  );
}

export function ResumoProdutoFolha({ produtoId, variacaoInicial, previa, semAbrirFicha, aoVender, avisoVender, onFechar }: ResumoProdutoFolhaProps) {
  const can = useCan();
  const { data: me } = useMe();
  const nav = useNavigate();
  const podeVerProduto = can("itens.produtos.ver");
  // sem quem leve o produto ao pedido, «Vender» abriria um pedido vazio: não é oferecido
  const podeVender = Boolean(aoVender);
  // a variação escolhida e a foto aberta sobrevivem à troca de vista (aparelho girado)
  const [varId, setVarId] = useEstadoDaTela("resumo:var", variacaoInicial ?? "");
  const [visor, setVisor] = useVisorDaTela(VISOR_DO_RESUMO);

  useReiniciarNaTela("resumo", [produtoId, variacaoInicial ?? ""], () => {
    setVarId(variacaoInicial ?? "");
    setVisor(null);
  });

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
    const doCadastro = new Map((d?.variacoes ?? []).map((v) => [v.id ?? "", v]));
    if (previa?.variacoes?.length) {
      return previa.variacoes.map((v) => ({ ...v, foto_id: doCadastro.get(v.id)?.foto_id ?? v.foto_id, lojas: doCadastro.get(v.id)?.estoque ?? [] }));
    }
    if (!d?.possui_variacoes) return [];
    return d.variacoes.map((v) => ({
      id: v.id ?? "",
      variacao: v.variacao,
      codigo: v.codigo ?? "",
      valor_venda: v.preco_na_loja ?? v.valor ?? precoPadrao,
      foto_id: v.foto_id ?? null,
      lojas: v.estoque ?? [],
    }));
  }, [d, previa, precoPadrao]);

  // sem variação escolhida (aberta pela linha do produto), a folha fala do produto, como a linha
  const ativa = varId ? (variacoes.find((v) => v.id === varId) ?? variacoes[0]) : undefined;
  const fotoAtiva = ativa ? (ativa.foto_id ?? fotoPrincipal) : fotoPrincipal;
  const codigoAtivo = ativa?.codigo || d?.codigo || previa?.codigo || "—";

  // o que a linha mostrou: a variação dela, ou o produto. A prévia sem variações (item fora da lista) só fala da variação que a abriu.
  const daLinha = !ativa || (!previa?.variacoes && ativa.id === variacaoInicial) ? previa : previa?.variacoes?.find((v) => v.id === ativa.id);
  const precoAtivo = daLinha?.valor_venda || ativa?.valor_venda || d?.preco_na_loja || precoPadrao || previa?.valor_venda || "";
  // quando o número é o da loja com preço próprio, o título diz de que loja ele é
  const naLoja = ativa ? d?.variacoes.find((v) => v.id === ativa.id)?.preco_na_loja : d?.preco_na_loja;
  const ehDaLoja = !daLinha?.precoNaLinha && !!naLoja && !!precoAtivo && parseNum(naLoja) === parseNum(precoAtivo);

  // sem variação marcada, o preço à vista é o do produto; o título diz isso quando alguma variação tem outro
  const precoEDoProduto = !ativa && variacoes.some((v) => v.valor_venda && parseNum(v.valor_venda) !== parseNum(precoAtivo));

  // O estoque também: loja, número e título são os do contexto de quem abriu; sem contexto, a loja atual («—» quando não há registro).
  const lojaDoEstoque = previa?.lojaId ?? lojaAtualId;
  const saldoDoProduto: readonly SaldoDaLoja[] = useMemo(
    () => (d?.possui_variacoes ? somarPorLoja(d.variacoes.flatMap((v) => v.estoque ?? [])) : (d?.lojas ?? [])),
    [d],
  );
  const registros: readonly SaldoDaLoja[] = ativa ? ativa.lojas : saldoDoProduto;
  // loja vazia é «todas»: soma os registros do cadastro
  const doCadastro = registros.filter((l) => (!lojaDoEstoque || l.loja_id === lojaDoEstoque) && l.atual !== undefined && l.atual !== "");
  const somar = (campo: "atual" | "minimo") => String(doCadastro.reduce((t, l) => t + parseNum(l[campo] ?? "0"), 0));
  const estoqueAtivo = daLinha?.estoque || (doCadastro.length ? somar("atual") : "");
  const minimoAtivo = daLinha?.minimo ?? somar("minimo");
  const estoque = estoqueAtivo === "" || daLinha?.estoqueNaLinha ? null : estoqueExibido(estoqueAtivo, minimoAtivo, unidade);
  const rotuloEstoque = previa?.estoqueRotulo ?? (lojaAtualNome ? `Estoque na loja ${lojaAtualNome}` : "Estoque");

  const outrasLojas = registros.filter((l) => l.loja_id !== lojaDoEstoque && l.atual !== undefined && l.atual !== "");
  // com o número somando todas as lojas, a lista é a divisão dele
  const tituloOutras = lojaDoEstoque ? "Estoque em outras lojas" : "Estoque por loja";

  // Monta a galeria do visor: variações (quando existem) ou todas as fotos cadastradas do produto.
  const fotosVisor = useMemo<FotoDoVisor[]>(() => {
    if (variacoes.length > 0) {
      const lista = galeriaDeVariacoes(variacoes, nomeProduto, fotoPrincipal);
      // o toque na foto do produto abre a foto dele, nunca a de uma variação (todas podem ter foto própria)
      if (fotoPrincipal && !lista.some((f) => f.id === fotoPrincipal)) lista.unshift({ id: fotoPrincipal, titulo: nomeProduto });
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
    setVisor({ fotos: fotosVisor, indice: Math.max(0, fotosVisor.findIndex((f) => f.id === fotoAtiva)) });
  };

  const irVender = () => {
    if (!produtoId) return;
    onFechar();
    aoVender?.(produtoId, ativa?.id, nomeProduto);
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
              {podeVender && <BotaoVender aviso={avisoVender} aoTocar={irVender} />}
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
                <dt>{ehDaLoja ? `Preço na loja ${d?.preco_loja_nome ?? ""}` : precoEDoProduto ? "Preço do produto" : "Preço"}</dt>
                <dd>{daLinha?.precoNaLinha ?? (precoAtivo ? brl(precoAtivo) : "—")}</dd>
              </div>
              <div className="fim">
                <dt>{rotuloEstoque}</dt>
                <dd data-tom={estoque?.tom}>
                  {daLinha?.estoqueNaLinha ?? estoque?.texto ?? "—"}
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
      {visor && <VisorFoto fotos={visor.fotos} indiceInicial={visor.indice} onFechar={() => setVisor(null)} />}
    </>
  );
}
