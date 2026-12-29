// Nova transferência entre lojas no celular (CEL-12, desenho `transferencia.webp`):
// lojas Origem e Destino com «Alterar», busca com câmera/código, Stepper por produto, lote quando o produto controla,
// observações e folha de confirmação mostrando o que vai mudar nos dois saldos.
import { ArrowDown, ArrowsLeftRight, DotsThreeVertical, Printer, Storefront } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useId, useRef, useState } from "react";
import { brl } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade, parseNum, qtd, virgula } from "../../../lib/numeros";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { useIrParaErro } from "../../../lib/ir-para-erro";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { api } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { Stepper } from "../../campo/Stepper";
import { EscolherLote, resumoLotes } from "../loteComum";
import { useTransferenciaForm } from "../transferenciasRegras";
import { BuscaProdutoEstoque, FolhaLeitorCodigo, useProdutoPorCodigo, FolhaSelecionarLoja, useRolarAoTopo } from "./comum-celular";
import "./estoque-celular.css";

export default function TransferenciaFormCelular() {
  useRolarAoTopo();
  const fmt = useFormatosGerais();
  const nav = useNavigate();
  const liberar = useRef<() => void>(() => {});
  const { lojas, sujo, setTocou, origem, setOrigem, destino, setDestino, linhas, setLinhas, comSaldos, obs, setObs, erros, adicionar, total, unidades, salvar, salvando } = useTransferenciaForm("1", () => liberar.current());
  const saida = useSaidaSegura(sujo);
  liberar.current = saida.liberar;
  const [alterarLoja, setAlterarLoja] = useEstadoDaTela<"origem" | "destino" | null>("transferencia:alterar-loja", null);
  const [leitorAberto, setLeitorAberto] = useEstadoDaTela("transferencia:leitor", false);
  const [escolhendoLote, setEscolhendoLote] = useEstadoDaTela<number | null>("transferencia:escolhendo-lote", null);
  const [confirmando, setConfirmando] = useEstadoDaTela("transferencia:confirmando", false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [imprimirAoSalvar, setImprimirAoSalvar] = useEstadoDaTela("transferencia:imprimir", false);
  const buscaRef = useRef<HTMLDivElement>(null);
  const irParaErro = useIrParaErro(".est-erro");
  const idObs = useId();
  // na transferência instantânea o destino já recebe; sem acesso à configuração, a confirmação mostra o saldo atual do destino
  // erro-silencioso: só decide qual saldo do destino a confirmação mostra; sem a configuração, mostra o saldo atual
  const config = useQuery({ queryKey: ["estoque-config"], queryFn: () => api.call(api.client.GET("/estoque/configuracoes")), retry: false, enabled: confirmando });
  const instantanea = config.data?.transferencia_transito === false;

  const alterarQtd = (i: number, n: number) => {
    setTocou(true);
    if (n <= 0) {
      setLinhas((ls) => ls.filter((_, j) => j !== i));
      return;
    }
    setLinhas((ls) => ls.map((l, j) => (j === i ? { ...l, quantidade: virgula(String(n)), lotes_saida: undefined } : l)));
  };

  const { lerCodigo, abrirCom } = useProdutoPorCodigo(async (id) => {
    setTocou(true);
    await adicionar(id);
  });

  const temSemCusto = comSaldos.some((l) => l.custo === "");
  const listaLojas = lojas.data ?? [];
  const nomeLoja = (id: string) => listaLojas.find((l) => l.id === id)?.nome ?? "Selecionar loja";

  /** A resposta recusada fecha a confirmação e leva ao primeiro campo com erro. */
  const enviar = async () => {
    await salvar(imprimirAoSalvar, () => setConfirmando(false));
    irParaErro();
  };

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
            aoEscolher={(s) => {
              setTocou(true);
              void adicionar(s.id);
            }}
            aoLerCodigo={() => setLeitorAberto(true)}
            abrirCom={abrirCom}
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
                      instantanea
                        ? { titulo: "Destino depois", valor: comUnidade(qtd((parseNum(l.saldoDestino) || 0) + qNum), l.unidade) }
                        : { titulo: "Destino atual", valor: comUnidade(qtd(l.saldoDestino), l.unidade) },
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
