// DUP-260: a prova de entrega (foto, assinatura, quem recebeu e o recebimento) uma vez só, para o aparelho do entregador (`pages/campo/Entregas.tsx`) e o quadro
// do escritório (`pages/vendas/EntregasQuadro.tsx`). Cada tela fica com a sua moldura (folha ou modal), os botões de voltar/cancelar e o envio (fila offline ou direto).
// As classes `ent-*` vêm do CSS que cada tela já carrega; o que difere entre as duas está em `VARIANTES`.
import { Camera } from "@phosphor-icons/react";
import { useState } from "react";
import { brl } from "../lib/format";
import { numeroPlano } from "../lib/numeros";
import { FORMAS_RECEBIMENTO, lerProva, RECEBEU_NOME_MAX, type FormaRecebimento } from "../lib/offline/entregas-regras";
import { reduzirFoto } from "../lib/reduzir-foto";
import { AssinaturaPad } from "./AssinaturaPad";
import { Field, Input, useToast } from "./ui";

const ERRO_VALOR_ID = "prova-valor-erro";

/** `campo` abre a câmera traseira e marca o lugar da foto; `quadro` anexa um arquivo. `chips` é o prefixo das classes das formas de pagamento. */
const VARIANTES = {
  campo: { captura: "environment", tirar: "Tirar foto", marcaVazia: true, chips: "cp" },
  quadro: { captura: undefined, tirar: "Anexar foto", marcaVazia: false, chips: "eq" },
} as const;

/** O estado da prova: os campos, o que a regra diz deles (`lerProva`) e o `confirmar`, que só grava com a prova pronta e uma gravação por vez. */
export function useProvaEntrega(aReceber: string) {
  const toast = useToast();
  const [foto, setFoto] = useState<string | null>(null);
  const [assinatura, setAssinatura] = useState<string | null>(null);
  const [nome, setNome] = useState("");
  const [forma, setForma] = useState<FormaRecebimento | "">("");
  const [valor, setValor] = useState("");
  const [salvando, setSalvando] = useState(false);
  const lida = lerProva({ aReceber, nome, foto, assinatura, forma, valor });
  const tirar = async (f?: File) => {
    if (!f) return;
    try {
      setFoto(await reduzirFoto(f));
    } catch {
      toast("Não foi possível ler a foto. Tente novamente.", "erro");
    }
  };
  /** A falha de `gravar` sobe para quem chamou (cada tela avisa do seu jeito); o botão volta a valer. */
  const confirmar = async (gravar: (dados: typeof lida.dados) => Promise<void>) => {
    if (!lida.pronto || salvando) return;
    setSalvando(true);
    try {
      await gravar(lida.dados);
    } finally {
      setSalvando(false);
    }
  };
  return { ...lida, aReceber, foto, tirar, setAssinatura, nome, setNome, forma, setForma, valor, setValor, salvando, confirmar };
}

type Prova = ReturnType<typeof useProvaEntrega>;

/** Os campos, sem moldura: entram direto no corpo de quem chama. */
export function CamposProva({ prova, variante }: { prova: Prova; variante: keyof typeof VARIANTES }) {
  const v = VARIANTES[variante];
  const valorRecebido = prova.mostraValor && (
    <Field label="Valor recebido (vazio = total)" error={prova.erroValor} errorId={ERRO_VALOR_ID} className="ent-campo">
      <Input kind="decimal" inputMode="decimal" value={prova.valor} onChange={(ev) => prova.setValor(ev.target.value)} placeholder={numeroPlano(Number(prova.aReceber), 2)} data-testid="prova-valor" />
    </Field>
  );
  return (
    <>
      <div className="ent-foto">
        {prova.foto ? <img src={prova.foto} alt="Foto da entrega" /> : v.marcaVazia && <span className="ent-foto-vazia"><Camera className="ic" />Sem foto</span>}
        <label className="btn sm">
          <Camera className="ic" />{prova.foto ? "Outra foto" : v.tirar}
          <input type="file" accept="image/*" capture={v.captura} hidden onChange={(ev) => void prova.tirar(ev.target.files?.[0])} data-testid="prova-foto" />
        </label>
      </div>
      <div>
        <p className="ent-rot">Assinatura de quem recebeu</p>
        <AssinaturaPad onMudar={prova.setAssinatura} legenda="Assine acima da linha" desabilitado={prova.salvando} />
      </div>
      <label className="ent-campo">Nome de quem recebeu
        <input value={prova.nome} onChange={(ev) => prova.setNome(ev.target.value)} maxLength={RECEBEU_NOME_MAX} autoComplete="off" placeholder="Ex.: Juliana (balconista)" data-testid="prova-nome" />
      </label>
      {prova.receber && (
        <div>
          <p className="ent-rot">Recebedor {brl(prova.aReceber)}?</p>
          <div className={`${v.chips}-chips`} role="group" aria-label="Forma de pagamento">
            {FORMAS_RECEBIMENTO.map(([k, l]) => (
              <button key={k} type="button" className={`${v.chips}-chip ${prova.forma === k ? "on" : ""}`} aria-pressed={prova.forma === k} onClick={() => prova.setForma(k)} data-testid={`prova-forma-${k}`}>{l}</button>
            ))}
          </div>
          {variante === "quadro" ? valorRecebido && <div style={{ marginTop: 10 }}>{valorRecebido}</div> : valorRecebido}
        </div>
      )}
    </>
  );
}

/** «Confirmar entrega», para o rodapé de quem chama. */
export function ConfirmarProva({ prova, type, onClick }: { prova: Prova; type?: "button"; onClick: () => void }) {
  return (
    <button type={type} className="btn primary" disabled={!prova.pronto || prova.salvando} onClick={onClick} data-testid="prova-confirmar" aria-describedby={prova.erroValor ? ERRO_VALOR_ID : undefined}>{prova.salvando ? "Salvando…" : "Confirmar entrega"}</button>
  );
}
