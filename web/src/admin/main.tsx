import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { t } from '../lib/i18n'
import { lockZoom } from '../lib/zoom'
import AdminApp from './AdminApp'
import '../styles.css'

lockZoom()
document.title = t('OpenBot · 管理后台')
document.body.classList.add('admin-body')

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter basename="/admin">
      <AdminApp />
    </BrowserRouter>
  </StrictMode>,
)
