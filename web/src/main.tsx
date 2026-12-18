import React from 'react'
import ReactDOM from 'react-dom/client'
import App from './App'
import { log } from './log'
import './styles.css'

addEventListener('error', (e) => log('js', 'error', { message: e.message, file: e.filename, line: e.lineno }))
addEventListener('unhandledrejection', (e) => log('js', 'unhandledrejection', { reason: String(e.reason) }))

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
)
