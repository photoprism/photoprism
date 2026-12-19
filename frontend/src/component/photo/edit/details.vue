<template>
  <div class="p-tab p-tab-photo-details">
    <v-form ref="form" validate-on="invalid-input" class="p-form p-form-photo-details-meta" accept-charset="UTF-8" tabindex="-1" @submit.prevent="save">
      <div class="form-body">
        <div class="form-controls">
          <v-row density="compact" class="align-start">
            <v-col cols="3" sm="2" class="form-thumb">
              <div>
                <img :alt="view.model.Title" :src="view.model.thumbnailUrl('tile_500')" class="clickable" @click.stop.prevent.exact="openPhoto()" />
              </div>
            </v-col>
            <v-col cols="9" sm="10" class="d-flex align-self-stretch flex-column ga-4">
              <v-text-field
                v-model="view.model.Title"
                :append-inner-icon="view.model.TitleSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Title, $pgettext('Photo', 'Title'))"
                :label="$pgettext('Photo', 'Title')"
                placeholder=""
                autocomplete="off"
                density="comfortable"
                class="input-title"
              ></v-text-field>
              <v-textarea
                v-model="view.model.Caption"
                :append-inner-icon="view.model.CaptionSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Caption, $gettext('Caption'))"
                autocomplete="off"
                auto-grow
                :label="$gettext('Caption')"
                placeholder=""
                :rows="1"
                density="comfortable"
                class="input-caption"
              ></v-textarea>
            </v-col>
          </v-row>
          <v-row density="compact">
            <v-col cols="4" lg="2">
              <v-autocomplete
                :model-value="view.model.Day > 0 ? view.model.Day : null"
                :disabled="disabled"
                :error="invalidDate"
                :label="$gettext('Day')"
                :placeholder="$gettext('Unknown')"
                :prepend-inner-icon="$vuetify.display.xs ? undefined : 'mdi-calendar'"
                autocomplete="off"
                hide-details
                hide-no-data
                :items="options.Days()"
                item-title="text"
                item-value="value"
                density="comfortable"
                validate-on="input"
                :rules="rules.day(false)"
                class="input-day"
                @update:model-value="setDay"
              >
              </v-autocomplete>
            </v-col>
            <v-col cols="4" lg="2">
              <v-autocomplete
                :model-value="view.model.Month > 0 ? view.model.Month : null"
                :disabled="disabled"
                :error="invalidDate"
                :label="$gettext('Month')"
                :placeholder="$gettext('Unknown')"
                autocomplete="off"
                hide-details
                hide-no-data
                :items="options.MonthsShort()"
                item-title="text"
                item-value="value"
                density="comfortable"
                validate-on="input"
                :rules="rules.month(false)"
                class="input-month"
                @update:model-value="setMonth"
              >
              </v-autocomplete>
            </v-col>
            <v-col cols="4" lg="2">
              <v-autocomplete
                :model-value="view.model.Year > 0 ? view.model.Year : null"
                :disabled="disabled"
                :error="invalidDate"
                :label="$gettext('Year')"
                :placeholder="$gettext('Unknown')"
                autocomplete="off"
                hide-details
                hide-no-data
                :items="options.Years(1900)"
                item-title="text"
                item-value="value"
                density="comfortable"
                validate-on="input"
                :rules="rules.year(false, 1000)"
                class="input-year"
                @update:model-value="setYear"
              >
              </v-autocomplete>
            </v-col>
            <v-col cols="6" lg="2">
              <v-text-field
                v-model="time"
                :append-inner-icon="view.model.TakenSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :label="view.model.timeIsUTC() ? 'UTC' : $gettext('Local Time')"
                :prepend-inner-icon="$vuetify.display.xs ? undefined : 'mdi-clock-time-eight-outline'"
                autocomplete="off"
                autocorrect="off"
                autocapitalize="none"
                hide-details
                density="comfortable"
                validate-on="input"
                :rules="rules.time()"
                class="input-local-time"
                @update:model-value="setTime"
              ></v-text-field>
            </v-col>
            <v-col cols="6" lg="4">
              <v-autocomplete
                :key="timeZoneKey"
                :model-value="view.model.TimeZone"
                :disabled="disabled"
                :label="$gettext('Time Zone')"
                hide-no-data
                item-value="ID"
                item-title="Name"
                :items="options.TimeZones()"
                density="comfortable"
                class="input-timezone"
                @update:model-value="setTimeZone"
              ></v-autocomplete>
            </v-col>
            <v-col cols="12" sm="6" md="6">
              <p-meta-location-input
                :key="view.model.UID"
                ref="locationInput"
                :latlng="[view.model.Lat, view.model.Lng]"
                :disabled="disabled"
                :label="locationLabel"
                density="comfortable"
                :show-map-button="!placesDisabled"
                :map-button-title="$gettext('Adjust Location')"
                :map-button-disabled="placesDisabled"
                class="input-coordinates"
                @update:latlng="updateLatLng"
                @changed="onLocationChanged"
                @open-map="adjustLocation"
              ></p-meta-location-input>
            </v-col>
            <v-col cols="12" sm="6" md="4">
              <v-autocomplete
                v-model="view.model.Country"
                :append-inner-icon="view.model.PlaceSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :readonly="!!(view.model.Lat || view.model.Lng)"
                :label="$gettext('Country')"
                hide-no-data
                autocomplete="off"
                item-value="Code"
                item-title="Name"
                :items="countries"
                density="comfortable"
                validate-on="input"
                :rules="rules.country(true)"
                class="input-country"
              >
              </v-autocomplete>
            </v-col>
            <v-col cols="2" class="hidden-sm-and-down">
              <v-text-field
                v-model="view.model.Altitude"
                :disabled="disabled"
                flat
                autocomplete="off"
                autocorrect="off"
                autocapitalize="none"
                :label="$gettext('Altitude (m)')"
                placeholder=""
                color="surface-variant"
                density="comfortable"
                validate-on="input"
                :rules="rules.number(false, -10000, 1000000)"
                class="input-altitude"
                style="flex: 0 0 120px"
              ></v-text-field>
            </v-col>
            <v-col cols="12" md="6" class="p-camera-select">
              <v-select
                v-model="view.model.CameraID"
                :append-inner-icon="view.model.CameraSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :placeholder="$gettext('Camera')"
                :menu-props="{ maxHeight: 346 }"
                autocomplete="off"
                hide-details
                item-value="ID"
                item-title="Name"
                :items="cameraOptions"
                prepend-inner-icon="mdi-camera"
                density="comfortable"
                class="input-camera"
              >
              </v-select>
            </v-col>
            <v-col cols="6" md="3">
              <v-text-field
                v-model="view.model.Iso"
                :disabled="disabled"
                autocomplete="off"
                autocorrect="off"
                autocapitalize="none"
                label="ISO"
                placeholder=""
                density="comfortable"
                validate-on="input"
                :rules="rules.number(false, 0, 128000)"
                class="input-iso"
              ></v-text-field>
            </v-col>
            <v-col cols="6" md="3">
              <v-text-field
                v-model="view.model.Exposure"
                :disabled="disabled"
                autocomplete="off"
                autocorrect="off"
                autocapitalize="none"
                :label="$gettext('Exposure')"
                placeholder=""
                density="comfortable"
                validate-on="input"
                :rules="rules.text(false, 0, PhotoMaxLength.Exposure, $gettext('Exposure'))"
                class="input-exposure"
              ></v-text-field>
            </v-col>
            <v-col cols="12" md="6" class="p-lens-select">
              <v-select
                v-model="view.model.LensID"
                :append-inner-icon="view.model.CameraSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :placeholder="$gettext('Lens')"
                :menu-props="{ maxHeight: 346 }"
                autocomplete="off"
                hide-details
                item-value="ID"
                item-title="Name"
                :items="lensOptions"
                prepend-inner-icon="mdi-camera-iris"
                density="comfortable"
                class="input-lens"
              >
              </v-select>
            </v-col>
            <v-col cols="6" md="3">
              <v-text-field
                v-model="view.model.FNumber"
                :disabled="disabled"
                autocomplete="off"
                autocorrect="off"
                autocapitalize="none"
                :label="$gettext('F Number')"
                placeholder=""
                density="comfortable"
                validate-on="input"
                :rules="rules.number(false, 0, 256)"
                class="input-fnumber"
              ></v-text-field>
            </v-col>
            <v-col cols="6" md="3">
              <v-text-field
                v-model="view.model.FocalLength"
                :disabled="disabled"
                autocomplete="off"
                :label="$gettext('Focal Length')"
                placeholder=""
                density="comfortable"
                validate-on="input"
                :rules="rules.number(false, 0, 128000)"
                class="input-focal-length"
              ></v-text-field>
            </v-col>
          </v-row>
          <v-row density="compact">
            <v-col cols="12" md="6">
              <v-textarea
                v-model="view.model.Details.Subject"
                :append-inner-icon="view.model.Details.SubjectSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Subject, $gettext('Subject'))"
                autocomplete="off"
                auto-grow
                :label="$gettext('Subject')"
                placeholder=""
                :rows="1"
                density="comfortable"
                class="input-subject"
              ></v-textarea>
            </v-col>
            <v-col cols="12" md="6">
              <v-text-field
                v-model="view.model.Details.Copyright"
                :append-inner-icon="view.model.Details.CopyrightSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Copyright, $gettext('Copyright'))"
                autocomplete="off"
                :label="$gettext('Copyright')"
                placeholder=""
                density="comfortable"
                class="input-copyright"
              ></v-text-field>
            </v-col>
            <v-col cols="12" md="6">
              <v-text-field
                v-model="view.model.Details.Artist"
                :append-inner-icon="view.model.Details.ArtistSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Artist, $gettext('Artist'))"
                autocomplete="off"
                :label="$gettext('Artist')"
                placeholder=""
                density="comfortable"
                class="input-artist"
              ></v-text-field>
            </v-col>
            <v-col cols="12" md="6">
              <v-textarea
                v-model="view.model.Details.License"
                :append-inner-icon="view.model.Details.LicenseSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.License, $gettext('License'))"
                autocomplete="off"
                auto-grow
                :label="$gettext('License')"
                placeholder=""
                :rows="1"
                density="comfortable"
                class="input-license"
              ></v-textarea>
            </v-col>
            <v-col cols="12" md="8">
              <v-textarea
                v-model="view.model.Details.Keywords"
                :append-inner-icon="view.model.Details.KeywordsSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Keywords, $gettext('Keywords'))"
                autocomplete="off"
                auto-grow
                :label="$gettext('Keywords')"
                placeholder=""
                :rows="1"
                density="default"
                class="input-keywords"
              ></v-textarea>
            </v-col>
            <v-col cols="12" md="4">
              <v-textarea
                v-model="view.model.Details.Notes"
                :append-inner-icon="view.model.Details.NotesSrc === 'manual' ? 'mdi-check' : ''"
                :disabled="disabled"
                :rules="rules.text(false, 0, PhotoMaxLength.Notes, $gettext('Notes'))"
                autocomplete="off"
                auto-grow
                :label="$gettext('Notes')"
                placeholder=""
                :rows="1"
                density="default"
                class="input-notes"
              ></v-textarea>
            </v-col>
          </v-row>
        </div>
      </div>
      <div v-if="!disabled" class="form-actions form-actions--sticky">
        <div class="action-buttons">
          <v-btn
            color="button"
            variant="flat"
            :aria-label="view.model?.wasChanged() ? $gettext('Discard changes and close') : $gettext('Close')"
            class="action-discard action-close"
            @click.stop="close"
          >
            <span v-if="view.model?.wasChanged()">{{ $gettext(`Discard`) }}</span>
            <span v-else>{{ $gettext(`Close`) }}</span>
          </v-btn>
          <v-btn
            color="highlight"
            variant="flat"
            :disabled="!view.model?.wasChanged() && !inReview"
            :aria-label="inReview ? $gettext(`Approve and save changes`) : $gettext('Save changes')"
            class="action-save action-apply action-approve"
            @click.stop="save(false)"
          >
            <span v-if="inReview">{{ $gettext(`Approve`) }}</span>
            <span v-else>{{ $gettext(`Save`) }}</span>
          </v-btn>
        </div>
      </div>
    </v-form>
    <p-meta-location-dialog
      :visible="locationDialog"
      :latlng="[view.model.Lat ? Number(view.model.Lat) : 0, view.model.Lng ? Number(view.model.Lng) : 0]"
      @close="locationDialog = false"
      @confirm="confirmLocation"
    ></p-meta-location-dialog>
  </div>
</template>

<script>
import Thumb from "model/thumb";
import { MaxLength as PhotoMaxLength, isInReview } from "model/photo";
import * as options from "options/options";
import { rules } from "common/form";
import PMetaLocationDialog from "component/meta/location/dialog.vue";
import PMetaLocationInput from "component/meta/location/input.vue";

export default {
  name: "PTabPhotoDetails",
  components: {
    PMetaLocationDialog,
    PMetaLocationInput,
  },
  props: {
    uid: {
      type: String,
      default: "",
    },
  },
  emits: ["close"],
  data() {
    return {
      view: this.$view.getData(),
      disabled: !this.$config.feature("edit"),
      config: this.$config.values,
      all: {
        colors: [{ label: this.$gettext("Unknown"), name: "" }],
      },
      readonly: this.$config.get("readonly"),
      options,
      rules,
      PhotoMaxLength,
      countries: options.Countries(),
      featReview: this.$config.feature("review"),
      showDatePicker: false,
      showTimePicker: false,
      invalidDate: false,
      dateChanged: false,
      timeZoneKey: 0,
      time: "",
      locationLabel: this.$gettext("Location"),
      locationDialog: false,
      rtl: this.$isRtl,
      placesDisabled: !this.$config.feature("places"),
    };
  },
  computed: {
    cameraOptions() {
      return this.config.cameras;
    },
    lensOptions() {
      return this.config.lenses;
    },
    // inReview reports whether saving also approves the picture.
    inReview() {
      return this.featReview && isInReview(this.view.model.Quality);
    },
    // takenTime identifies the capture time and zone of the model, so the time field can follow outside updates.
    takenTime() {
      return `${this.view?.model?.TimeZone}|${this.view?.model?.TakenAt}|${this.view?.model?.TakenAtLocal}`;
    },
  },
  watch: {
    uid() {
      this.syncData();
    },
    // takenTime resyncs the time field when the model's time is replaced, e.g. by a label or file update,
    // unless the field holds an edit that has not been applied yet.
    takenTime() {
      if (!this.dateChanged) {
        this.syncTime();
      }
    },
  },
  created() {
    this.syncData();
  },
  mounted() {
    // Seed validation so the per-field `:rules` are active from the
    // first render. Without this, Vuetify's `validate-on="invalid-input"`
    // default keeps the rules dormant until the first failed validate()
    // — which means overlength input renders no error and save() can
    // proceed against an invalid value. Mirrors page/settings/account.vue.
    this.$refs.form?.validate?.();
  },
  methods: {
    // setDay applies a manual date selection.
    setDay(v) {
      this.dateChanged = true;
      if (Number.isInteger(v?.value)) {
        this.view.model.Day = v?.value;
        this.clampDayToValidRange();
        this.syncTime();
      } else if (!v) {
        // Day set to unknown -> set Year to unknown and update TakenAtLocal day to 01
        this.view.model.Day = -1;
        this.view.model.Year = -1;
        this.updateModel();
      } else if (this.rules.isNumberRange(v, 1, 31)) {
        this.view.model.Day = Number(v);
        this.clampDayToValidRange();
        this.syncTime();
      }
    },
    // setMonth applies a manual date selection.
    setMonth(v) {
      this.dateChanged = true;
      if (Number.isInteger(v?.value)) {
        this.view.model.Month = v?.value;
        this.clampDayToValidRange();
        this.syncTime();
      } else if (!v) {
        // Month set to unknown -> set Year to unknown
        this.view.model.Month = -1;
        this.view.model.Year = -1;
        this.syncTime();
      } else if (this.rules.isNumberRange(v, 1, 12)) {
        this.view.model.Month = Number(v);
        this.clampDayToValidRange();
        this.syncTime();
      }
    },
    // setYear applies a manual date selection.
    setYear(v) {
      this.dateChanged = true;
      if (Number.isInteger(v?.value)) {
        this.view.model.Year = v?.value;
        this.clampDayToValidRange();
        this.syncTime();
      } else if (!v) {
        // Year set to unknown
        this.view.model.Year = -1;
        this.syncTime();
      } else if (this.rules.isNumberRange(v, 1000, Number(new Date().getUTCFullYear()))) {
        this.view.model.Year = Number(v);
        this.clampDayToValidRange();
        this.syncTime();
      }
    },
    // Returns the effective year used for validation: explicit year or from TakenAtLocal if unknown
    effectiveYear() {
      if (this.view?.model?.Year && this.view.model.Year > 0) {
        return this.view.model.Year;
      }
      const y = this.view?.model?.TakenAtLocal ? parseInt(this.view.model.TakenAtLocal.substring(0, 4)) : new Date().getUTCFullYear();
      return isNaN(y) ? new Date().getUTCFullYear() : y;
    },
    // Returns the effective month used for validation: explicit month or from TakenAtLocal if unknown
    effectiveMonth() {
      if (this.view?.model?.Month && this.view.model.Month > 0) {
        return this.view.model.Month;
      }
      const m = this.view?.model?.TakenAtLocal ? parseInt(this.view.model.TakenAtLocal.substring(5, 7)) : new Date().getUTCMonth() + 1;
      return isNaN(m) ? new Date().getUTCMonth() + 1 : m;
    },
    // Clamp day to the maximum valid day of the current effective month/year
    clampDayToValidRange() {
      const day = this.view?.model?.Day || 0;
      if (day <= 0) {
        return;
      } // Unknown day stays unknown
      const y = this.effectiveYear();
      const m = this.effectiveMonth();
      // JS Date trick: day 0 of next month yields last day of current month
      const maxDay = new Date(Date.UTC(y, m, 0)).getUTCDate();
      if (day > maxDay) {
        this.view.model.Day = maxDay;
      }
    },
    // setTime applies a valid manual time edit.
    setTime() {
      this.dateChanged = true;
      if (this.rules.isTime(this.time)) {
        this.updateModel();
      }
    },
    // syncData refreshes the editor after loading or saving a photo.
    syncData() {
      this.dateChanged = false;
      this.syncLocation();
      this.syncTime();
    },
    syncLocation() {
      if (this.view?.model?.hasId() && this.view?.model?.Place?.PlaceID && this.view?.model?.Place?.PlaceID !== "zz" && this.view?.model?.Place?.Label) {
        this.locationLabel = this.view.model.Place.Label;
      } else {
        this.locationLabel = this.$gettext("Location");
      }
    },
    // setTimeZone applies pending date edits, then changes the zone with Photo.changeTimeZone.
    // A cleared or refused selection re-renders the field, so it shows the zone that is kept.
    setTimeZone(zone) {
      if (!zone || (this.dateChanged && !this.updateModel())) {
        this.timeZoneKey++;
        return;
      }

      this.view.model.changeTimeZone(zone);

      if (this.view.model.TimeZone !== zone) {
        this.timeZoneKey++;
        return;
      }

      this.dateChanged = false;
      this.syncTime();
    },
    // syncTime refreshes the time input from the current photo values.
    syncTime() {
      if (!this.view?.model.hasId()) {
        return;
      }

      const taken = this.view.model.getDateTime();
      this.time = taken.toFormat("HH:mm:ss");
    },
    // updateModel applies manual calendar fields and time to the capture timestamps and reports whether they are valid.
    updateModel() {
      if (!this.view?.model.hasId()) {
        return false;
      }

      const localDate = this.view.model.setLocalTime(this.time);

      this.invalidDate = !localDate.isValid;

      if (this.invalidDate) {
        return false;
      }

      if (this.view.model.Day === 0) {
        this.view.model.Day = localDate.day;
      }

      if (this.view.model.Month === 0) {
        this.view.model.Month = localDate.month;
      }

      if (this.view.model.Year === 0) {
        this.view.model.Year = localDate.year;
      }

      return true;
    },
    openPhoto() {
      this.$lightbox.openModels(Thumb.fromPhotos([this.view.model]), 0);
    },
    // save validates and persists the edited photo.
    save(close) {
      // Apply coordinates typed but not yet applied, so the position the field shows is saved.
      this.$refs.locationInput?.applyPending?.();

      if (this.invalidDate) {
        this.$notify.error(this.$gettext("Invalid date"));
        return Promise.resolve();
      }

      const form = this.$refs.form;
      const validate = typeof form?.validate === "function" ? form.validate() : Promise.resolve({ valid: true });

      return Promise.resolve(validate).then((result) => {
        if (result && result.valid === false) {
          this.$notify.error(this.$gettext("Changes could not be saved"));
          return;
        }

        if (this.dateChanged) {
          this.updateModel();
          if (this.invalidDate) {
            this.$notify.error(this.$gettext("Invalid date"));
            return;
          }
        }

        // Photo.update() runs trimInputs() before the PUT.
        return this.view.model.update().then(() => {
          if (close) {
            this.$emit("close");
          }

          this.syncData();
        });
      });
    },
    close() {
      this.$emit("close");
    },
    adjustLocation() {
      this.locationDialog = true;
    },
    confirmLocation(data) {
      if (data && data.lat !== undefined && data.lng !== undefined) {
        this.updateLatLng([data.lat, data.lng]);
        this.onLocationChanged(data);
      }

      this.locationDialog = false;
    },
    updateLatLng(latlng) {
      this.view.model.Lat = latlng[0];
      this.view.model.Lng = latlng[1];
      this.view.model.PlaceSrc = "manual";
    },
    onLocationChanged(data) {
      if (data?.location?.country) {
        this.view.model.Country = data.location.country;
      }

      if (data?.location?.place?.label) {
        this.locationLabel = data.location.place.label;
      } else {
        this.locationLabel = this.$gettext("Location");
      }
    },
  },
};
</script>
