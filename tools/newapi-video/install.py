"""Apply the video integration to a clean New API rc.52 source tree."""

import argparse
import hashlib
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('source', type=Path)
    root = parser.parse_args().source.resolve()
    package = Path(__file__).resolve().parent
    changes = {}
    anchors = {
        'controller/model.go': ('1d2dca97817ccd056edcdecaed9092eb1bc118629abc496a2f2986fae617f469', [
            ('!helper.HasModelBillingConfig(modelName) {', '!helper.HasModelBillingConfig(modelName) && !hasVideoAliasPrice(modelName) {')]),
        'router/api-router.go': ('db6db2a148562acfadef1f2dcad6268fd6ffb115cae790ad252ad9bbb5629d10', [
            ('optionRoute.GET("/model_pricing",', 'optionRoute.GET("/video-import/:id", controller.VideoImport)\n\t\t\toptionRoute.POST("/video-import/:id", controller.VideoImport)\n\t\t\toptionRoute.GET("/model_pricing",')]),
        'model/pricing.go': ('baab1b5266ee722cf6959bd8fd251d56d8b8259c697764b7472739e203ea2384', [
            ('advancedCustomConfigs := loadPricing', 'videoPrices := publishedVideoPrices(enableAbilities)\n\tadvancedCustomConfigs := loadPricing'),
            ('modelSupportEndpointsStr[ability.Model] = endpoints', 'if _, ok := videoPrices[ability.Model]; ok {\n\t\t\tendpoints = []string{string(constant.EndpointTypeOpenAIVideo)}\n\t\t}\n\t\tmodelSupportEndpointsStr[ability.Model] = endpoints'),
            ('pricingMap = append(pricingMap, pricing)', 'if row, ok := videoPrices[model]; ok {\n\t\t\trow.displayPricing(&pricing)\n\t\t}\n\t\tpricingMap = append(pricingMap, pricing)')]),
        'web/src/features/channels/components/drawers/channel-mutate-drawer.tsx': ('ac8b446830932d0b3b5103b2f9c49acaed9694654889039770ab45c92cac7074', [
            ("import { ROLE }", "import { VideoImport } from '../video-import'\nimport { ROLE }"),
            ('</SheetTitle>', '''</SheetTitle>
                  {currentRow && currentUser?.role === ROLE.SUPER_ADMIN && currentType === CHANNEL_TYPE_TASK_PLUGIN && currentTaskPluginKey === 'yingce-video' && (
                    <VideoImport channelId={currentRow.id} baseUrl={currentBaseUrl ?? ''} disabled={form.formState.isDirty || isSubmitting} onSaved={() => onOpenChange(false)} />
                  )}''')]),
    }
    for relative, (digest, replacements) in anchors.items():
        path = root / relative
        raw = path.read_bytes()
        if hashlib.sha256(raw).hexdigest() != digest:
            parser.error(f'{relative} differs from clean v1.0.0-rc.52')
        text = raw.decode()
        for old, new in replacements:
            if text.count(old) != 1:
                parser.error(f'missing integration point in {relative}')
            text = text.replace(old, new)
        changes[path] = text.encode()
    for filename, relative in {
        'plugin.js': 'plugins/tasks/yingce-video/plugin.js',
        'video_import.go': 'controller/video_import.go',
        'video_price.go': 'setting/billing_setting/video_price.go',
        'video_pricing.go': 'model/video_pricing.go',
        'video_import_test.go': 'controller/video_import_test.go',
        'video-import.tsx': 'web/src/features/channels/components/video-import.tsx',
    }.items():
        path = root / relative
        if path.exists():
            parser.error(f'{relative} already exists')
        changes[path] = (package / filename).read_bytes()
    for path, data in changes.items():
        path.parent.mkdir(exist_ok=True, parents=True)
        path.write_bytes(data)


if __name__ == '__main__':
    main()
