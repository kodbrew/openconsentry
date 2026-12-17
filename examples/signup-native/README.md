# Sign-up example (React Native, Expo)

A sign-up screen that can't be passed until the person reads and accepts the documents of the `signup` gate, using `@openconsentry/react-native`. The app gets a short-lived client token from the example backend in `../signup/server.mjs`, which holds the secret key.

## Run it

1. Start OpenConsentry, create a workspace with a `signup` gate and an application key ([Quick start](../../docs/guide/quickstart.md)).
2. Start the example backend:

   ```sh
   cd ../signup
   OPENCONSENTRY_URL=http://localhost:8080 OPENCONSENTRY_KEY=oc_test_… npm run server
   ```
3. Build the SDK packages from this repository and install the app (it installs them as tarballs, the way it would from npm):

   ```sh
   npm run sdk
   ```

   Run it again after every change to the SDK. It installs the tarballs by name on purpose: a plain `npm install` takes the version recorded in `package-lock.json` and can reuse npm's cached copy of an older tarball with the same version.
4. Start the app in the iOS simulator (or scan the QR code with Expo Go):

   ```sh
   EXPO_PUBLIC_OPENCONSENTRY_URL=http://localhost:8080 npx expo start --ios --port 8082
   ```

   On an Android emulator or a real phone, `localhost` is the device itself: set `EXPO_PUBLIC_OPENCONSENTRY_URL` and `EXPO_PUBLIC_BACKEND_URL` to your computer's address.

## End-to-end test

`e2e/signup.yaml` is a [Maestro](https://maestro.dev) flow. It enters a new user id, checks that **Continue** does nothing before the required documents are read, reads and accepts both, and expects the welcome screen.

```sh
maestro test -e RUN=$(date +%s) e2e/signup.yaml
```
