import { useRef } from "react";
import { useModoUI } from "../shell/modo-ui";
import { useLayer } from "./layers";

/** Uma entrada no histórico por etapa adiantada (no toque): o «voltar» do aparelho desce uma. */
export function VoltaDaEtapa({ aoVoltar }: { aoVoltar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  const toque = useModoUI() !== "desktop";
  useLayer(true, ref, aoVoltar, false, toque);
  return <span ref={ref} hidden />;
}
