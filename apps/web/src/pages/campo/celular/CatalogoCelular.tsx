// Catálogo do novo pedido no celular (CEL-05): grupos numa coluna fixa, produtos à direita com a quantidade na própria linha,
// variações abertas no lugar e o total com o próximo passo no rodapé. Dados, busca e folha do produto são os do catálogo de
// sempre (`useTelaDoCatalogo`, `Itens`); aqui muda o desenho.
import type { Schemas } from "@nitrous/api-client";
import { Eye, MagnifyingGlass, Plus, Storefront, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { createContext, useContext, useEffect, useState } from "react";
import { hojeISO } from "../../../lib/datas";
import { brl } from "../../../lib/format";
import { palavrasDe, soSemelhantes, tituloSemelhantes, contemPalavras } from "../../../lib/trechos";
import { parseNum } from "../../../lib/numeros";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import {
  BotaoExpandirVariacoes,
  ColunaGrupos,
  LinhaProdutoGrupo,
  LinhaVariacaoGrupo,
  ListaVariacoesGrupo,
  type GrupoDaColuna,
} from "../../../ui/celular/ProdutosPorGrupo";
import { useMe } from "../../../lib/session";
import { ResumoProdutoFolha, type PreviaProdutoResumo } from "../../../ui/celular/ResumoProdutoFolha";
import { galeriaDeVariacoes, VisorFoto, type FotoDoVisor } from "../../../ui/celular/VisorFoto";
import { ComMicrofone } from "../../../ui/Microfone";
import { Empty, Spinner, useToast } from "../../../ui/ui";
import { saldoVendavel } from "../alternativas-regras";
import { CartaoRotaHoje } from "../CartaoRotaHoje";
import { precoPadrao, subCampo, useCarrinho } from "../carrinho";
import { chaveGrupo, Destaque, Estoque, Itens, useEscopo, useTelaDoCatalogo, type LinhaProps } from "../Catalogo";
import { fotosDosGrupos } from "../catalogo-local";
import { ChipAlternativas } from "../ChipAlternativas";
import { FolhaProduto } from "../FolhaProduto";
import { PrecoProduto } from "../Promo";
import { useRegrasCampo } from "../regras";
import { Stepper } from "../Stepper";
import { AvisoParado } from "./AvisoParado";
import { contagemDeItens, proximoPasso } from "./proximo";
import "../pedido.css";
import "./pedido-celular.css";

type Item = Schemas["CampoItem"];
type Variacao = Schemas["CampoVariacao"];
type GrupoCampo = Schemas["CampoGrupo"];

type Lista = {
  aberta: string;
  alternar: (id: string) => void;
  verFoto: (i: Item) => void;
  verResumo: (i: Item, variacaoId?: string) => void;
};
const DaLista = createContext<Lista>({
  aberta: "",
  alternar: () => undefined,
  verFoto: () => undefined,
  verResumo: () => undefined,
});

/** O total do produto no pedido; só as linhas com quantidade leem o pedido. */
function TotalNoPedido({ id }: { id: string }) {
  const c = useCarrinho();
  const total = c.linhas.filter((l) => (l.pai_id ?? l.item_id) === id).reduce((t, l) => t + subCampo(l), 0);
  return <span className="num">{brl(total)}</span>;
}

/** O preço de tabela do produto ou da variação (a sem preço próprio segue o produto). */
const precoDoCampo = (i: Item, v?: Variacao) => precoPadrao(v?.precos.length ? { ...i, precos: v.precos } : i);

/** Preço (com a promoção) e estoque (com «Vencido») como a linha mostra: o resumo usa os mesmos, para nunca dizer outra coisa. */
function celulasDoCampo(i: Item, promos: LinhaProps["promos"], v?: Variacao) {
  return {
    preco: <PrecoProduto item={v ? { ...i, variacao_id: v.item_id } : i} preco={precoDoCampo(i, v)} unidade={i.unidade} promos={promos} className="cc-preco num" />,
    estoque: i.tipo === "servico" ? null : <Estoque i={v ? { ...i, estoque: v.estoque, validades: v.validades } : i} />,
  };
}

function LinhaVariacao({ i, v, promos }: { i: Item; v: Variacao; promos: LinhaProps["promos"] }) {
  const { verFoto, verResumo } = useContext(DaLista);
  const c = useCarrinho();
  const toast = useToast();
  const nome = `${i.nome} ${v.variacao}`;
  const linha = c.linhas.find((l) => l.item_id === v.item_id && l.variacao === v.variacao);
  const qtd = parseNum(linha?.quantidade) || 0;
  const preco = precoDoCampo(i, v);
  const celulas = celulasDoCampo(i, promos, v);
  const somar = () => {
    const { desfazer } = c.adicionar(i, { variacao: v });
    const semSaldo = i.tipo !== "servico" && saldoVendavel(v, hojeISO()) <= 0;
    toast(`Adicionado: ${nome}${semSaldo ? (Number(v.estoque) > 0 ? " · estoque vencido" : " · sem estoque na loja") : ""}`, "ok", { rotulo: "Desfazer", aoTocar: desfazer });
  };
  return (
    <LinhaVariacaoGrupo
      fotoId={i.foto_id}
      mostrarFoto={Boolean(i.foto_id)}
      nome={v.variacao}
      testid="campo-variacao"
      controleEmLinha
      aoTocarFoto={i.foto_id ? () => verFoto(i) : undefined}
      aoTocar={() => verResumo(i, v.item_id)}
      colunas={[
        { titulo: "Preço", valor: celulas.preco },
        i.tipo !== "servico" && { titulo: "Estoque", valor: celulas.estoque },
        linha ? { titulo: "Total", valor: <span className="num">{brl(subCampo(linha))}</span> } : null,
      ]}
      controle={
        qtd > 0 ? (
          <Stepper nome={nome} valor={qtd} lixeira onMenos={() => c.mudarQtd(v.item_id, v.variacao, qtd - 1)} onMais={() => c.mudarQtd(v.item_id, v.variacao, qtd + 1)} onDigitar={(n) => c.mudarQtd(v.item_id, v.variacao, n)} />
        ) : (
          <button type="button" className="cp-add" aria-label={`Adicionar ${nome}`} disabled={!c.carregado || !preco} onClick={somar}>
            <Plus className="ic" />
          </button>
        )
      }
    />
  );
}

function LinhaCatalogo({ i, q, oculto, qtd, carregado, mudarQtd, onAbrir, onAdicionar, onAlternativa, promos }: LinhaProps) {
  const { aberta, alternar, verFoto } = useContext(DaLista);
  const expandida = i.possui_variacoes && aberta === i.id;
  const celulas = celulasDoCampo(i, promos);
  const alternativas = !!onAlternativa && i.tipo !== "servico" && !i.possui_variacoes && !!i.alternativas?.length && saldoVendavel(i, hojeISO()) <= 0;
  return (
    <LinhaProdutoGrupo
      fotoId={i.foto_id}
      nomeTexto={i.nome}
      nome={
        <>
          <Destaque texto={i.nome} q={q} />
          {oculto && <span className="cp-oculto" data-testid="campo-oculto">oculto p/ vendedor</span>}
        </>
      }
      secundaria={<span className="mono"><Destaque texto={i.codigo} q={q} /></span>}
      testid="campo-produto"
      itemId={i.id}
      controleEmLinha
      expandida={expandida}
      aoTocarFoto={i.foto_id ? () => verFoto(i) : undefined}
      aoTocar={() => onAbrir(i)}
      rotuloTocar={`Abrir ${i.nome}`}
      colunas={[
        { titulo: "Preço", valor: celulas.preco },
        i.tipo !== "servico" && { titulo: "Estoque", valor: celulas.estoque },
        qtd > 0 && { titulo: "Total", valor: <TotalNoPedido id={i.id} /> },
      ]}
      controle={
        i.possui_variacoes ? (
          <BotaoExpandirVariacoes
            expandida={expandida}
            comBorda
            rotulo={`Selecionar variação de ${i.nome}`}
            selo={qtd > 0 ? <b className="num">{qtd}</b> : undefined}
            aoTocar={() => alternar(i.id)}
          />
        ) : qtd > 0 ? (
          <Stepper nome={i.nome} valor={qtd} lixeira onMenos={() => mudarQtd(i.id, "", qtd - 1)} onMais={() => mudarQtd(i.id, "", qtd + 1)} onDigitar={(n) => mudarQtd(i.id, "", n)} />
        ) : (
          <button type="button" className="cp-add" aria-label={`Adicionar ${i.nome}`} disabled={!carregado} onClick={() => onAdicionar(i)}>
            <Plus className="ic" />
          </button>
        )
      }
      variacoes={
        expandida ? (
          <ListaVariacoesGrupo rotulo={`Variações de ${i.nome}`}>
            {i.variacoes.map((v) => <LinhaVariacao key={v.item_id} i={i} v={v} promos={promos} />)}
          </ListaVariacoesGrupo>
        ) : undefined
      }
      extra={alternativas ? <div className="cp-prod-alt"><ChipAlternativas itemId={i.id} quantidade={1} nome={i.nome} onVer={onAlternativa} /></div> : undefined}
    />
  );
}

/** A coluna de grupos (compartilhada via `ColunaGrupos`): foto do catálogo local, nome e o que já está no pedido. */
function ColunaDeGrupos({ grupos, escolhido, noPedido, onEscolher }: { grupos: GrupoCampo[]; escolhido: string; noPedido: (g: GrupoCampo) => number; onEscolher: (k: string) => void }) {
  const escopo = useEscopo();
  // erro-silencioso: a foto do grupo é enfeite; sem o catálogo do aparelho, sai o ícone de produto
  const fotos = useQuery({ queryKey: ["campo", "catalogo", "fotos-grupos", escopo?.loja_id], enabled: !!escopo, networkMode: "always", queryFn: () => fotosDosGrupos(escopo!) });
  const itens: GrupoDaColuna[] = grupos.map((g) => {
    const k = chaveGrupo(g);
    return { chave: k, nome: g.nome, fotoId: fotos.data?.[k], selo: noPedido(g), seloTexto: "no pedido" };
  });
  return <ColunaGrupos grupos={itens} escolhido={escolhido} aoEscolher={onEscolher} testidItem="campo-grupo" testidSelo="campo-grupo-pedido" />;
}

const ordemGrupos = (a: GrupoCampo, b: GrupoCampo) => Number(!a.id) - Number(!b.id) || a.nome.localeCompare(b.nome, "pt-BR", { sensitivity: "base" });

function previaDoCampo(i: Item, promos: LinhaProps["promos"], loja?: { id: string; nome: string } | null): PreviaProdutoResumo {
  const daFolha = (v?: Variacao) => {
    const c = celulasDoCampo(i, promos, v);
    return { precoNaLinha: c.preco, estoqueNaLinha: c.estoque ?? "—" };
  };
  return {
    // o saldo do catálogo é o da loja do vendedor
    ...(loja ? { lojaId: loja.id, estoqueRotulo: `Estoque na loja ${loja.nome}` } : {}),
    ...daFolha(),
    nome: i.nome,
    codigo: i.codigo,
    foto_id: i.foto_id,
    unidade_sigla: i.unidade,
    possui_variacoes: i.possui_variacoes,
    variacoes: i.variacoes.map((v) => ({ ...daFolha(v), id: v.item_id, variacao: v.variacao, codigo: v.codigo, estoque: v.estoque, foto_id: i.foto_id })),
  };
}

export default function CatalogoCelular() {
  const me = useMe().data;
  const { promos } = useRegrasCampo();
  const t = useTelaDoCatalogo();
  const { carrinho, texto, setTexto, q, comEstoque, setComEstoque, como, setComo, folha, setFolha, filtros, resumo, semEstoque, visaoCompleta, podeVerComo, adicionar, abrirFolha, abrirAlternativa } = t;
  const nav = useNavigate();
  const [grupoEscolhido, setGrupo] = useState("");
  const [aberta, setAberta] = useState("");
  const [visor, setVisor] = useState<{ fotos: FotoDoVisor[]; indice: number } | null>(null);
  const [resumoItem, setResumoItem] = useState<{ item: Item; variacaoId?: string } | null>(null);
  // «Vender» em Produtos chega aqui com o produto (`?vender=`): abre a folha dele uma vez; o endereço fica limpo para o «voltar»
  // e a atualização da página não abrirem de novo
  const pedido = useRouterState({ select: (s) => s.location.search as { vender?: string; busca?: string } });
  const prontoParaAbrir = !!t.escopo;
  useEffect(() => {
    if (!pedido.vender || !prontoParaAbrir) return;
    abrirAlternativa(pedido.vender, String(pedido.busca ?? ""));
    void nav({ to: "/campo", search: {} as never, replace: true });
  }, [pedido.vender, pedido.busca, prontoParaAbrir, abrirAlternativa, nav]);

  const grupos = [...t.grupos].sort(ordemGrupos);
  const grupo = grupos.find((g) => chaveGrupo(g) === grupoEscolhido) ?? grupos[0];
  const proximo = proximoPasso(carrinho);
  const gruposAchados = q && palavrasDe(q).length ? grupos.filter((g) => contemPalavras(g.nome, q)).slice(0, 2) : [];
  const abrirVisor = (i: Item) => {
    if (!i.foto_id) return;
    // o catálogo não guarda foto por variação: a do produto aparece uma vez, com o nome dele
    setVisor({ fotos: i.possui_variacoes && i.variacoes.length ? galeriaDeVariacoes(i.variacoes, i.nome, i.foto_id) : [{ id: i.foto_id, titulo: i.nome }], indice: 0 });
  };
  const lista: Lista = {
    aberta,
    alternar: (id) => setAberta((a) => (a === id ? "" : id)),
    verFoto: abrirVisor,
    verResumo: (item, variacaoId) => setResumoItem({ item, variacaoId }),
  };
  const irAoGrupo = (k: string) => (setTexto(""), setGrupo(k));

  const resultados = (itens: Item[], total: number) => (
    <>
      {soSemelhantes(q, itens) && <p className="cc-aviso" role="status">{tituloSemelhantes(q)}</p>}
      {(gruposAchados.length > 0 || itens.some((i) => i.possui_variacoes)) && (
        <section aria-label="Sugestões" className="cc-sugestoes">
          <h2 className="cc-cab">Sugestões</h2>
          {gruposAchados.map((g) => (
            <button type="button" key={chaveGrupo(g)} className="cc-sug" onClick={() => irAoGrupo(chaveGrupo(g))}>
              <b>{g.nome}</b>
              <small>Grupo com {g.quantidade} {g.quantidade === 1 ? "produto" : "produtos"}</small>
            </button>
          ))}
          {itens.filter((i) => i.possui_variacoes).slice(0, 3).map((i) => (
            <button type="button" key={i.id} className="cc-sug" onClick={() => (irAoGrupo(i.grupo_id || "sem"), setAberta(i.id))}>
              <b>{i.nome}</b>
              <small>{i.variacoes.length} {i.variacoes.length === 1 ? "variação" : "variações"}</small>
            </button>
          ))}
        </section>
      )}
      <h2 className="cc-cab" data-testid="campo-resumo" role="status">Produtos <span>{total} {total === 1 ? "resultado" : "resultados"}</span></h2>
    </>
  );

  return (
    <DaLista.Provider value={lista}>
      <div className="cc cel" data-testid="campo-catalogo">
        <div className="cc-topo">
          {carrinho.parado && <AvisoParado aoContinuar={carrinho.retomar} aoDescartar={carrinho.descartar} />}
          <CartaoRotaHoje />
          <label className="cp-busca">
            <MagnifyingGlass className="ic" />
            <ComMicrofone aoTexto={setTexto}>
              <input type="search" inputMode="search" placeholder="Produto, código ou marca" aria-label="Buscar produto" value={texto} onChange={(e) => setTexto(e.target.value)} />
            </ComMicrofone>
            {texto && (
              <button type="button" className="cp-busca-x" aria-label="Limpar busca" onClick={() => setTexto("")}>
                <X className="ic" />
              </button>
            )}
          </label>
          <div className="cp-chips" role="group" aria-label="Filtros do catálogo">
            <button type="button" className={`cp-chip ${comEstoque ? "on" : ""}`} aria-pressed={comEstoque} onClick={() => setComEstoque((v) => !v)} data-testid="campo-com-estoque">
              Com estoque
            </button>
            {podeVerComo && (
              <button type="button" className={`cp-chip ${como ? "on" : ""}`} aria-pressed={como} onClick={() => setComo((v) => !v)} data-testid="campo-como-vendedor">
                <Eye className="ic" />Ver como vendedor
              </button>
            )}
          </div>
        </div>
        {resumo.isPending ? (
          <div className="cp-centro"><Spinner /></div>
        ) : resumo.isError ? (
          <Empty title="Não foi possível carregar o catálogo" text="Confira a conexão e tente novamente." action={<button className="btn" onClick={() => void resumo.refetch()}>Tentar novamente</button>} />
        ) : !resumo.data ? null : !resumo.data.total && semEstoque > 0 ? (
          <Empty title="Nenhum produto com estoque nesta busca" text={`O filtro «Com estoque» está ativado: há ${semEstoque} ${semEstoque === 1 ? "resultado sem estoque" : "resultados sem estoque"} nesta loja.`} action={<button type="button" className="btn" onClick={() => setComEstoque(false)} data-testid="campo-ver-sem-estoque">Ver também sem estoque</button>} />
        ) : !resumo.data.total ? (
          <Empty title={q ? "Nenhum produto encontrado" : "Catálogo vazio"} text={q ? "Verifique o nome ou o código." : comEstoque ? "Nenhum produto com estoque nesta loja." : "Nenhum produto disponível para esta loja."} />
        ) : q ? (
          <div className="cc-busca-lista">
            <Itens f={filtros} visaoCompleta={visaoCompleta} onAbrir={abrirFolha} onAdicionar={adicionar} onAlternativa={abrirAlternativa} Linha={LinhaCatalogo} aoCarregar={resultados} />
          </div>
        ) : (
          grupo && (
            <div className="cel-pg-colunas com-divisoria">
              <ColunaDeGrupos grupos={grupos} escolhido={chaveGrupo(grupo)} noPedido={(g) => carrinho.qtdNoGrupo(g.id ?? null)} onEscolher={(k) => (setAberta(""), setGrupo(k))} />
              <section className="cc-lista" aria-label={grupo.nome} data-testid="campo-grupo-lista">
                <header className="cc-cab">
                  <h2>{grupo.nome}</h2>
                  <span>{grupo.quantidade} {grupo.quantidade === 1 ? "produto" : "produtos"}</span>
                </header>
                <Itens key={chaveGrupo(grupo)} grupo={chaveGrupo(grupo)} f={filtros} visaoCompleta={visaoCompleta} onAbrir={abrirFolha} onAdicionar={adicionar} onAlternativa={abrirAlternativa} Linha={LinhaCatalogo} />
              </section>
            </div>
          )
        )}
        {podeVerComo && !como && visaoCompleta && (
          <p className="cp-faixa"><Eye className="ic" />Visão do proprietário: todos os produtos, inclusive os ocultos para o vendedor</p>
        )}
        {como && (
          <p className="cp-faixa"><Storefront className="ic" />Visão do vendedor: apenas produtos com estoque ou de grupo liberado</p>
        )}
        {folha && <FolhaProduto key={`${folha.item.id}:${folha.variacaoId ?? ""}`} item={folha.item} variacaoInicial={folha.variacaoId} onAlternativa={abrirAlternativa} onClose={() => setFolha(null)} noCelular />}
        <ResumoProdutoFolha
          produtoId={resumoItem?.item.id ?? null}
          variacaoInicial={resumoItem?.variacaoId}
          previa={resumoItem ? previaDoCampo(resumoItem.item, promos, me?.loja_atual) : undefined}
          aoVender={(_pid, vid) => {
            if (!resumoItem) return;
            const item = resumoItem.item;
            setResumoItem(null);
            setFolha({ item, variacaoId: vid });
          }}
          onFechar={() => setResumoItem(null)}
        />
        {visor && <VisorFoto fotos={visor.fotos} indiceInicial={visor.indice} onFechar={() => setVisor(null)} />}
        {carrinho.carregado && carrinho.itens > 0 && (
          <RodapeTarefa resumo={{ rotulo: contagemDeItens(carrinho.itens), valor: brl(carrinho.totalFinal) }} acao={{ rotulo: proximo.rotulo, aoTocar: () => void nav({ to: proximo.to }) }} />
        )}
      </div>
    </DaLista.Provider>
  );
}
