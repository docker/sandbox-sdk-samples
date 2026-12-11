import ReactDOM from "react-dom/client";
import App from "./App";
import "./styles.css";

// No StrictMode: it mounts every component twice in development, and a
// terminal that is mounted, disposed and mounted again loses the output
// replayed into the first one.
ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(<App />);
