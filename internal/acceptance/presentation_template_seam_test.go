package acceptance_test

import (
	"errors"

	"github.com/easycraft/kleia/internal/adapters/wails"
)

// F7-10 seam: the only place the steps of presentation-template.feature
// reach what F7-10 creates, wired as cmd/assistant does:
//
//	ports.Settings.PresentationTemplate string: the user's default
//	  presentation template, the presentation_template key of the
//	  configuration file ("" or absent: none).
//
//	(*wails.SettingsService).SavePresentationTemplate(path string) error:
//	  saves the template chosen in Settings › Allowed folders; "" clears it.
//	  A path outside the allowed folders is refused with
//	  settings.template_outside_folders {path}, a file that is not a .pptx
//	  or .potx with settings.template_not_presentation {path}; a refused
//	  path leaves the setting as it was.
//
//	code.run implements command.Describer: its description follows the
//	  setting (files.Deps.Settings), see presentation_template_steps_test.go.
//
// Nothing else in the steps names these declarations. The method is reached
// through presentationTemplateSettings, so that the suite compiles before it
// exists and its scenarios fail at their step instead.

// presentationTemplateSettings is wails.SettingsService as the steps call it.
type presentationTemplateSettings interface {
	SavePresentationTemplate(path string) error
}

// errNoPresentationTemplateSetting: the settings service cannot save a
// presentation template yet.
var errNoPresentationTemplateSetting = errors.New(
	"wails.SettingsService has no SavePresentationTemplate(path string) error: the settings cannot save a presentation template")

// presentationTemplateService is the settings service's presentation template
// setting.
func presentationTemplateService(service *wails.SettingsService) (presentationTemplateSettings, error) {
	settings, ok := any(service).(presentationTemplateSettings)
	if !ok {
		return nil, errNoPresentationTemplateSetting
	}
	return settings, nil
}
