import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { t } from './lib/i18n'
import App from './App'
import LLMsPage from './components/LLMsPage'
import SharesPage from './components/SharesPage'
import ShareViewer from './components/ShareViewer'
import { lockZoom } from './lib/zoom'
import './styles.css'

lockZoom()
document.title = t('OpenBot · AI 工作空间')

const shareToken = new URLSearchParams(window.location.search).get('share')
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    {shareToken ? <ShareViewer token={shareToken} /> : (
      <BrowserRouter>
        <Routes>
          <Route path="/" element={<App />} />
          <Route path="/llms" element={<LLMsPage />} />
          <Route path="/shares" element={<SharesPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </BrowserRouter>
    )}
  </StrictMode>,
)
