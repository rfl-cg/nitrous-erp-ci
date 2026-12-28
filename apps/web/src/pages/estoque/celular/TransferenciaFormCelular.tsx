// Nova transferência entre lojas no celular (CEL-12, desenho `transferencia.webp`):
// lojas Origem e Destino com «Alterar», busca com câmera/código, Stepper por produto, lote quando o produto controla,
// observações e folha de confirmação mostrando o que vai mudar nos dois saldos.
import { ApiError } from "@nitrous/api-client";
import { ArrowDown, ArrowsLeftRight, DotsThreeVertical, Printer, Storefront } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";
import { imprimirDocumento } from "../../../lib/documentos";
import { msgCampos } from "../../../lib/erro";
import { brl } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { cabecalhoIdempotencia, useIntencao } from "../../../lib/idempotencia";
import { buscarItens, useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade, parseNum, qtd, virgula } from "../../../lib/numeros";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { api, useMe } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { Stepper } from "../../campo/Stepper";
import { corpoLinhasQtd, custoDoItem, type LinhaQtd } from "../comum";
import { EscolherLote, resumoLotes } from "../loteComum";
import { BuscaProdutoEstoque, FolhaLeitorCodigo, FolhaSelecionarLoja, useRolarAoTopo } from "./comum-celular";
import "./estoque-celular.css";

type Linha = LinhaQtd & { saldoDestino: string; lojas: { loja_id: string; atual?: string }[] };

export default function TransferenciaFormCelular() {
  useRolarAoTopo();
  const fmt = useFormatosGerais();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const lojas = useLojas();
  const [origem, setOrigem] = useState("");
  const [destino, setDestino] = useState("");
  const [linhas, setLinhas] = useState<Linha[]>([]);
  const [obs, setObs] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [tocou, setTocou] = useState(false);
  const [alterarLoja, setAlterarLoja] = useState<"origem" | "destino" | null>(null);
  const [leitorAberto, setLeitorAberto] = useState(false);
  const [escolhendoLote, setEscolhendoLote] = useState<number | null>(null);
  const [confirmando, setConfirmando] = useState(false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [imprimirAoSalvar, setImprimirAoSalvar] = useState(false);
  const intencao = useIntencao();
  const saida = useSaidaSegura(tocou || linhas.length > 0);
  const buscaRef = useRef<HTMLDivElement>(null);
  const idObs = useId();

  useEffect(() => {
    if (!origem && me.data?.loja_atual?.id) setOrigem(me.data.loja_atual.id);
  }, [me.data, origem]);
  useEffect(() => {
    if (!destino && lojas.data && origem) setDestino(lojas.data.find((l) => l.id !== origem)?.id ?? "");
  }, [lojas.data, origem, destino]);
  // trocar a origem limpa lotes escolhidos
  useEffect(() => {
    setLinhas((ls) => (ls.some((l) => l.lotes_saida?.length) ? ls.map((l) => ({ ...l, lotes_saida: undefined })) : ls));
  }, [origem]);

  const comSaldos = linhas.map((l) => ({
    ...l,
    saldo: l.lojas.find((x) => x.loja_id === origem)?.atual ?? "0",
    saldoDestino: l.lojas.find((x) => x.loja_id === destino)?.atual ?? "0",
  }));

  const adicionar = async (id: string) => {
    if (linhas.some((l) => l.item_id === id)) {
      setLinhas((ls) =>
        ls.map((l) => (l.item_id === id ? { ...l, quantidade: virgula(String((parseNum(l.quantidade) || 0) + 1)), lotes_saida: undefined } : l)),
      );
      return;
    }
    const p = await custoDoItem(id, "transferencia");
    if (p.possui_variacoes) {
      toast("Selecione a variação do produto.", "erro");
      return;
    }
    setLinhas((ls) => [
      ...ls,
      {
        item_id: p.id,
        foto_id: p.foto_id,
        nome: p.nome,
        codigo: p.codigo,
        unidade: p.unidade_sigla,
        saldo: "0",
        saldoDestino: "0",
        quantidade: "1",
        custo: p.custo_final ?? "",
        lojas: p.lojas,
        controla_lote: p.controla_lote,
      },
    ]);
  };

  const alterarQtd = (i: number, n: number) => {
    setTocou(true);
    if (n <= 0) {
      setLinhas((ls) => ls.filter((_, j) => j !== i));
      return;
    }
    setLinhas((ls) => ls.map((l, j) => (j === i ? { ...l, quantidade: virgula(String(n)), lotes_saida: undefined } : l)));
  };

  const lerCodigo = async (codigo: string) => {
    try {
      const achados = await buscarItens(codigo, "produto");
      const exato = achados.find((s) => s.codigo_barras === codigo || s.codigo === codigo) ?? achados[0];
      if (!exato) {
        toast(`Produto não encontrado para o código «${codigo}».`, "erro");
        return;
      }
      setTocou(true);
      await adicionar(exato.id);
    } catch {
      toast("Não foi possível consultar o código agora.", "erro");
    }
  };

  const total = comSaldos.reduce((s, l) => s + (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0), 0);
  const unidades = comSaldos.reduce((s, l) => s + (parseNum(l.quantidade) || 0), 0);
  const temSemCusto = comSaldos.some((l) => l.custo === "");
  const listaLojas = lojas.data ?? [];
  const nomeLoja = (id: string) => listaLojas.find((l) => l.id === id)?.nome ?? "Selecionar loja";

  const { executar: enviar, ocupado: salvando } = useAcaoUnica(async () => {
    setErros({});
    try {
      const body = { loja_origem_id: origem, loja_destino_id: destino, observacoes: obs, itens: corpoLinhasQtd(linhas, "saida") };
      const t = await intencao(body, (chave) =>
        api.call(api.client.POST("/transferencias", { params: { header: cabecalhoIdempotencia(chave) }, body })),
      );
      void qc.invalidateQueries({ queryKey: ["transferencias"] });
      void qc.invalidateQueries({ queryKey: ["posicao"] });
      void qc.invalidateQueries({ queryKey: ["movimentacoes-estoque-cel"] });
      toast(`Transferência nº ${t.numero} salva`);
      setConfirmando(false);
      saida.liberar();
      if (imprimirAoSalvar) {
        imprimirDocumento(undefined, () => {
          void nav({ to: "/estoque/transferencias" });
        });
      } else {
        void nav({ to: "/estoque/transferencias" });
      }
    } catch (e) {
      setConfirmando(false);
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível salvar agora.", "erro");
    }
  });

  const falta =
    listaLojas.length < 2 || !origem || !destino || origem === destino
      ? { texto: "Selecione lojas diferentes", ir: () => setAlterarLoja("destino") }
      : linhas.length === 0
        ? { texto: "Adicione um produto", ir: () => buscaRef.current?.scrollIntoView({ behavior: "smooth", block: "center" }) }
        : linhas.some((l) => !(parseNum(l.quantidade) > 0))
          ? { texto: "Informe a quantidade", ir: () => buscaRef.current?.scrollIntoView({ behavior: "smooth", block: "center" }) }
          : null;

  const alvoLote = escolhendoLote !== null ? comSaldos[escolhendoLote] : undefined;

  return (
    <div className="est-cel" onInput={() => setTocou(true)}>
      {saida.node}
      <Tela
        nome="estoque-transferencia-nova"
        topo={
          <Topo
            titulo="Transferência entre lojas"
            aoVoltar={() => void nav({ to: "/estoque/transferencias" })}
            acoes={[
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
        rodape={
          <RodapeTarefa
            resumo={{
              rotulo: `${linhas.length} ${linhas.length === 1 ? "produto" : "produtos"}`,
              valor: `${fmt.qtd(unidades)} ${unidades === 1 ? "unidade" : "unidades"}`,
            }}
            acao={{
              rotulo: "Confirmar envio",
              falta,
              aoTocar: () => {
                setImprimirAoSalvar(false);
                setConfirmando(true);
              },
              testid: "salvar-transferencia",
            }}
          />
        }
      >
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />

        {/* Cartão Origem / Destino conforme desenho `transferencia.webp` */}
        <div className="cel-cartao est-loja-card">
          <div className="est-loja-row">
            <Storefront className="est-loja-ico" aria-hidden="true" />
            <div className="est-loja-tx">
              <strong data-testid="tr-origem-nome">{nomeLoja(origem)}</strong>
              <small>Origem</small>
            </div>
            <button type="button" className="est-link-bt" onClick={() => setAlterarLoja("origem")} data-testid="tr-alterar-origem">
              Alterar
            </button>
          </div>
          <div className="est-loja-row">
            <ArrowDown className="est-loja-ico" aria-hidden="true" />
            <div className="est-loja-tx">
              <strong data-testid="tr-destino-nome">{nomeLoja(destino)}</strong>
              <small>Destino</small>
            </div>
            <button type="button" className="est-link-bt" onClick={() => setAlterarLoja("destino")} data-testid="tr-alterar-destino">
              Alterar
            </button>
          </div>
        </div>
        {listaLojas.length >= 2 && (
          <div className="est-inverter">
            <button
              type="button"
              className="est-link-bt"
              onClick={() => {
                setTocou(true);
                setOrigem(destino);
                setDestino(origem);
              }}
            >
              <ArrowsLeftRight aria-hidden="true" style={{ verticalAlign: "-2px", marginRight: 6 }} />
              Inverter lojas
            </button>
          </div>
        )}
        {listaLojas.length < 2 && (
          <p className="est-aviso">Cadastre outra loja em Configurações › Lojas para transferir estoque.</p>
        )}
        {erros.loja_origem_id && <p className="est-erro">{erros.loja_origem_id}</p>}
        {erros.loja_destino_id && <p className="est-erro">{erros.loja_destino_id}</p>}

        <div ref={buscaRef}>
          <BuscaProdutoEstoque
            placeholder="Adicionar produto"
            aoEscolher={(s) => {
              setTocou(true);
              void adicionar(s.id);
            }}
            aoLerCodigo={() => setLeitorAberto(true)}
          />
        </div>
        {erros.itens && <p className="est-erro" role="alert">{erros.itens}</p>}

        {comSaldos.length > 0 && (
          <Secao titulo="Produtos">
            <div className="cel-cartao">
              <ul className="lp-lista" aria-label="Itens da transferência">
                {comSaldos.map((l, i) => {
                  const qNum = parseNum(l.quantidade) || 0;
                  return (
                    <LinhaProduto
                      key={l.item_id}
                      foto={l.foto_id}
                      nome={l.nome}
                      colunas={[
                        { titulo: "Saldo na origem", valor: comUnidade(qtd(l.saldo), l.unidade) },
                        { titulo: "Saldo no destino", valor: comUnidade(qtd(l.saldoDestino), l.unidade) },
                      ]}
                      controle={
                        <Stepper
                          lixeira
                          nome={l.nome}
                          unidade={l.unidade}
                          valor={qNum}
                          onMenos={() => alterarQtd(i, Math.max(0, qNum - 1))}
                          onMais={() => alterarQtd(i, qNum + 1)}
                          onDigitar={(n) => alterarQtd(i, n)}
                        />
                      }
                    >
                      {erros[`itens.${i}.quantidade`] && <p className="est-erro">{erros[`itens.${i}.quantidade`]}</p>}
                      {l.controla_lote && (
                        <div className="est-lote-bloco">
                          <button type="button" className="est-lote-bt" onClick={() => setEscolhendoLote(i)} data-testid="escolher-lote">
                            {l.lotes_saida?.length ? `Lote: ${resumoLotes(l.lotes_saida)}` : "Lote: automático (vence primeiro) · Selecionar"}
                          </button>
                        </div>
                      )}
                    </LinhaProduto>
                  );
                })}
              </ul>
            </div>
          </Secao>
        )}

        <Secao titulo="Observações internas">
          <div className="cel-cartao est-cartao">
            <div className="est-campo">
              <label htmlFor={idObs}>Observações</label>
              <textarea id={idObs} rows={3} value={obs} onChange={(e) => setObs(e.target.value)} placeholder="Incluídas na impressão A4 da transferência" />
            </div>
            <dl className="est-totais">
              <div className="est-total-linha">
                <dt>Valor total</dt>
                <dd data-testid="total-transferencia">{temSemCusto ? "Sem custo" : brl(total)}</dd>
              </div>
            </dl>
          </div>
        </Secao>
      </Tela>

      <FolhaDeAcoes
        aberta={maisAberto}
        onFechar={() => setMaisAberto(false)}
        acoes={[
          {
            rotulo: "Salvar e imprimir",
            icone: Printer,
            aoTocar: () => {
              if (falta) return falta.ir();
              setImprimirAoSalvar(true);
              setConfirmando(true);
            },
          },
        ]}
      />

      <FolhaSelecionarLoja
        aberta={alterarLoja !== null}
        titulo={alterarLoja === "origem" ? "Loja de origem" : "Loja de destino"}
        lojas={listaLojas}
        selecionada={alterarLoja === "origem" ? origem : destino}
        desabilitada={alterarLoja === "origem" ? destino : origem}
        aoFechar={() => setAlterarLoja(null)}
        aoEscolher={(id) => {
          setTocou(true);
          if (alterarLoja === "origem") setOrigem(id);
          else setDestino(id);
        }}
      />

      <FolhaLeitorCodigo aberta={leitorAberto} aoFechar={() => setLeitorAberto(false)} aoLer={lerCodigo} />

      {alvoLote && escolhendoLote !== null && (
        <EscolherLote
          open
          onClose={() => setEscolhendoLote(null)}
          itemId={alvoLote.item_id}
          nome={alvoLote.nome}
          quantidade={alvoLote.quantidade}
          uso="saida"
          lojaId={origem}
          inicial={alvoLote.lotes_saida}
          onUsar={(ls) =>
            setLinhas((all) => all.map((x, j) => (j === escolhendoLote ? { ...x, lotes_saida: ls } : x)))
          }
        />
      )}

      {/* Confirmação que explica exatamente o que vai mudar nos dois saldos */}
      <Folha
        aberta={confirmando}
        titulo="Confirmar transferência"
        onFechar={() => setConfirmando(false)}
        testid="folha-confirmar-transferencia"
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Voltar", aoTocar: () => setConfirmando(false) }}
            acao={{
              rotulo: imprimirAoSalvar ? "Enviar e imprimir" : "Confirmar envio",
              rotuloCarregando: "Enviando…",
              carregando: salvando,
              aoTocar: enviar,
              testid: "confirmar-transferencia",
            }}
          />
        }
      >
        <div className="est-filtros">
          <p className="est-mudo">
            Saída em <strong>{nomeLoja(origem)}</strong> e envio para <strong>{nomeLoja(destino)}</strong>:
          </p>
          <div className="cel-cartao">
            <ul className="lp-lista" aria-label="Resumo dos itens da transferência">
              {comSaldos.map((l) => {
                const qNum = parseNum(l.quantidade) || 0;
                const saldoOrigDepois = (parseNum(l.saldo) || 0) - qNum;
                return (
                  <LinhaProduto
                    key={l.item_id}
                    foto={l.foto_id}
                    nome={l.nome}
                    colunas={[
                      { titulo: "Enviar", valor: comUnidade(qtd(l.quantidade), l.unidade) },
                      { titulo: "Origem depois", valor: comUnidade(qtd(saldoOrigDepois), l.unidade), tom: saldoOrigDepois < 0 ? "perigo" : undefined },
                      { titulo: "Destino atual", valor: comUnidade(qtd(l.saldoDestino), l.unidade) },
                    ]}
                  />
                );
              })}
            </ul>
          </div>
          {!temSemCusto && (
            <dl className="est-totais">
              <div className="est-total-linha">
                <dt>Valor total</dt>
                <dd>{brl(total)}</dd>
              </div>
            </dl>
          )}
        </div>
      </Folha>
    </div>
  );
}
