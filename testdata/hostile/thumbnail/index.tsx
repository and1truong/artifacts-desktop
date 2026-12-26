import { useEffect, useState } from "react";

// Green only once it has mounted and had an animation frame.
export default function App() {
  const [drawn, setDrawn] = useState(false);
  useEffect(() => {
    requestAnimationFrame(() => setDrawn(true));
  }, []);
  return (
    <div style={{ height: "100vh", padding: 80, fontSize: 64, color: "#fff", background: drawn ? "#00a000" : "#c00000" }}>
      {drawn ? "Synthetic TSX artifact, drawn" : "not drawn"}
    </div>
  );
}
