import entry from './entry'
import management from './management'
import personal from './personal'
import insights from './insights'
import workspace from './workspace'
import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import siwc from './siwc'
import { en as fingerprint } from '@/fingerprint/locales'
import admin from './admin'
import misc from './misc'

export default {
  ...entry,
  management,
  personal,
  ...insights,
  workspace,
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  siwc,
  fingerprint,
  admin,
  ...misc,
}
