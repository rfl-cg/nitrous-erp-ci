import "./modelo-oficial.css";
import { type Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../lib/session";
import { ErroOpcoes } from "./ErroCarregar";
import { Field, Input, Select } from "./ui";

// WhatsApp oficial (Meta Cloud API): rótulos de categoria e editor/prévia de variáveis de um modelo aprovado.
// Reaproveitado na gaveta da Central, no envio de modelo dentro da conversa (WA-T1), no envio de pedidos e boletos (WA-T2)
// e na visão de uso por categoria (WA-T3).

export type ModeloOficialItem = Schemas["ModeloOficial"];

export const CATEGORIA_META: Record<string, string> = {
  service: "Serviço",
  utility: "Utilidade",
  marketing: "Marketing",
  authentication: "Autenticação",
};

export const CATEGORIA_META_DESC: Record<string, string> = { ...CATEGORIA_META, service: "Serviço (janela de 24 h)" };

/** Substitui {{1}}, {{2}}… pelos valores digitados para mostrar a prévia exata ao operador. */
export function renderizarModeloMeta(corpo: string, variaveis: string[]): string {
  return corpo.replace(/\{\{\s*(\d+)\s*\}\}/g, (match, num) => {
    const idx = Number(num) - 1;
    const val = idx >= 0 && idx < variaveis.length ? variaveis[idx].trim() : "";
    return val || match;
  });
}

/** Confere se todas as variáveis exigidas pelo modelo têm uma linha não vazia (limite da Meta: 1.024 caracteres). */
export function variaveisModeloValidas(modelo: ModeloOficialItem | undefined, valores: string[]): boolean {
  if (!modelo) return false;
  if (valores.length !== modelo.num_variaveis) return false;
  return valores.every((v) => {
    const t = v.trim();
    return t.length > 0 && t.length <= 1024 && !/[\n\t]/.test(t);
  });
}

/** Monta a lista inicial de variáveis de um modelo, aproveitando sugestões (ex.: nome do cliente em {{1}}). */
export function iniciaisModeloMeta(numVariaveis: number, sugestoes: string[] = []): string[] {
  return Array.from({ length: numVariaveis }, (_, i) => (sugestoes[i] ?? "").replace(/[\r\n\t]+/g, " ").trim());
}

/** Campos das variáveis {{1}}, {{2}}… e prévia ao vivo do modelo oficial selecionado. */
export function CamposVariaveisModelo({
  modelo,
  valores,
  onChange,
  dicaVariaveis,
}: {
  modelo: ModeloOficialItem;
  valores: string[];
  onChange: (novos: string[]) => void;
  dicaVariaveis?: string;
}) {
  return (
    <div className="mo-bloco" data-testid="modelo-oficial-campos">
      <div className="mo-meta">
        <span className="status s-ok">{CATEGORIA_META[modelo.categoria] ?? modelo.categoria}</span>
        <span>{modelo.idioma}</span>
        {modelo.exige_documento && <span className="status s-draft">Cabeçalho: PDF</span>}
      </div>
      {modelo.num_variaveis > 0 && (
        <div className="mo-vars">
          {Array.from({ length: modelo.num_variaveis }, (_, i) => (
            <Field key={i} label={`Variável {{${i + 1}}}`} hint={i === 0 ? dicaVariaveis : undefined}>
              <Input
                value={valores[i] ?? ""}
                maxLength={1024}
                onChange={(e) => {
                  const copia = [...valores];
                  copia[i] = e.target.value.replace(/[\r\n\t]+/g, " ");
                  onChange(copia);
                }}
                aria-label={`Variável ${i + 1} do modelo`}
                data-testid={`modelo-var-${i + 1}`}
              />
            </Field>
          ))}
        </div>
      )}
      <p className="mo-previa-rotulo">Prévia da mensagem{modelo.exige_documento ? " (enviado com o PDF anexado no cabeçalho)" : ""}:</p>
      <pre className="mo-previa" data-testid="modelo-oficial-previa">
        {renderizarModeloMeta(modelo.corpo, valores) || `[modelo ${modelo.nome}]`}
      </pre>
    </div>
  );
}

export type EscolhaModeloOficial = {
  nome: string;
  idioma: string;
  variaveis: string[];
  valido: boolean;
};

/**
 * Seletor opcional de modelo aprovado com documento (PDF) no cabeçalho (WA-T2).
 * Só aparece quando o canal de WhatsApp da empresa está ligado no provedor oficial (Meta) e conectado na Central;
 * nos demais casos não mostra nada e deixa o fluxo de envio idêntico ao de sempre.
 */
export function SeletorModeloDocumento({
  ativo,
  sugestoes = [],
  dicaVariaveis,
  somenteTexto = false,
  onChange,
}: {
  ativo: boolean;
  /** O envio direto deste fluxo é só texto, sem PDF (boleto): muda os avisos do seletor. */
  somenteTexto?: boolean;
  sugestoes?: string[];
  dicaVariaveis?: string;
  onChange: (escolha: EscolhaModeloOficial | null) => void;
}) {
  const estado = useQuery({
    queryKey: ["wa-oficial-estado"],
    queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/oficial")),
    enabled: ativo,
  });
  const oficialEmUso = !!estado.data?.disponivel && !!estado.data?.conectada && !!estado.data?.em_uso;
  const modelos = useQuery({
    queryKey: ["wa-oficial-modelos"],
    queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/oficial/modelos")) as Promise<ModeloOficialItem[]>,
    enabled: ativo && oficialEmUso,
  });
  const [idSel, setIdSel] = useState("");
  const [valores, setValores] = useState<string[]>([]);

  if (!ativo) return null;
  if (estado.isError) return <ErroOpcoes q={estado} oque="o estado do WhatsApp oficial" />;
  if (!oficialEmUso) return null;

  const docs = (modelos.data ?? []).filter((m) => m.aprovado && m.exige_documento);
  const selecionado = docs.find((m) => `${m.nome}:${m.idioma}` === idSel);

  function escolher(novoId: string) {
    setIdSel(novoId);
    const mod = docs.find((m) => `${m.nome}:${m.idioma}` === novoId);
    if (!mod) {
      setValores([]);
      onChange(null);
      return;
    }
    const ini = iniciaisModeloMeta(mod.num_variaveis, sugestoes);
    setValores(ini);
    onChange({ nome: mod.nome, idioma: mod.idioma, variaveis: ini.map((v) => v.trim()), valido: variaveisModeloValidas(mod, ini) });
  }

  function atualizarValores(novos: string[]) {
    setValores(novos);
    if (selecionado) {
      onChange({
        nome: selecionado.nome,
        idioma: selecionado.idioma,
        variaveis: novos.map((v) => v.trim()),
        valido: variaveisModeloValidas(selecionado, novos),
      });
    }
  }

  return (
    <div className="mo-bloco" data-testid="modelo-doc-seletor">
      {modelos.isPending && <p className="muted">Carregando modelos do WhatsApp oficial…</p>}
      <ErroOpcoes q={modelos} oque="os modelos do WhatsApp oficial" />
      {modelos.isSuccess && docs.length === 0 && (
        <p className="mo-nota" role="status">
          WhatsApp oficial ativo: nenhum modelo aprovado com documento (PDF) no cabeçalho.{" "}
          {somenteTexto ? "Sem modelo, o boleto é enviado apenas como texto, e somente dentro da janela de 24 h." : "Sem modelo, o PDF só sai dentro da janela de 24 h."}
        </p>
      )}
      {docs.length > 0 && (
        <>
          <Field
            label={somenteTexto ? "Modelo oficial (com o boleto em PDF)" : "Modelo oficial (PDF fora da janela de 24 h)"}
            hint={
              somenteTexto
                ? "Sem modelo, é enviado apenas o texto com a linha digitável (sem PDF), e somente se o cliente enviou mensagem nas últimas 24 h."
                : "Mantenha o envio direto se o cliente enviou mensagem nas últimas 24 h; caso contrário, selecione um modelo aprovado com PDF."
            }
          >
            <Select
              value={idSel}
              onChange={(e) => escolher(e.target.value)}
              options={[
                { value: "", label: somenteTexto ? "Só texto (dentro da janela de 24 h)" : "Envio direto (dentro da janela de 24 h)" },
                ...docs.map((m) => ({ value: `${m.nome}:${m.idioma}`, label: `${m.nome} (${m.idioma})` })),
              ]}
              aria-label="Modelo oficial com PDF"
              data-testid="modelo-doc-select"
            />
          </Field>
          {selecionado && (
            <CamposVariaveisModelo
              modelo={selecionado}
              valores={valores}
              onChange={atualizarValores}
              dicaVariaveis={dicaVariaveis}
            />
          )}
        </>
      )}
    </div>
  );
}
